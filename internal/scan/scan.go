// Package scan performs the read-only filesystem pass that turns rules into
// Candidates. It never mutates the disk.
//
// Design notes:
//   - The walk respects the symlink jail: it never follows a link. Deleting
//     a link later removes only the link, which is safe; but we must never
//     size or traverse through one.
//   - Sizing is a cheap rollup (cleanzo's dir_sizes approach): we stat files
//     directly rather than shelling out to `du`.
//   - Concurrency is bounded. Directory enumeration runs on a worker pool so
//     we keep several disks busy without spawning unbounded goroutines.
//   - Every public entry takes a context so the GUI/CLI can cancel mid-scan.
package scan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

// Options tunes a scan.
type Options struct {
	// Env resolves "~" and OS paths.
	Env paths.Env
	// Now anchors age computation. Defaults to time.Now().
	Now time.Time
	// Workers bounds the parallel directory-sizing pool. Defaults to 8.
	Workers int
	// ExtraProtected are additional absolute protected paths (user rules).
	ExtraProtected []string
	// IncludeUnknown, when true, also reports agents whose binary is absent
	// but whose home remains (orphan directories).
	IncludeOrphans bool
}

// Result is the outcome of one scan.
type Result struct {
	Candidates []domain.Candidate
	// Agents is the list of agents that contributed candidates.
	Agents []*registry.Agent
	// Errors are non-fatal per-path problems (unreadable dirs, stat
	// failures). A scan succeeds even with errors; they are surfaced so the
	// UI can show "N paths could not be read".
	Errors []ScanError
}

// ScanError is a non-fatal problem encountered while reading the disk.
type ScanError struct {
	Path string
	Err  error
}

// Scanner reads the disk and produces candidates.
type Scanner struct {
	opts  Options
	guard *safety.Guard
}

// New builds a Scanner.
func New(opts Options) *Scanner {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Workers <= 0 {
		opts.Workers = 8
	}
	return &Scanner{
		opts:  opts,
		guard: safety.NewGuard(opts.Env, opts.Now, opts.ExtraProtected),
	}
}

// Run scans every detected agent (or, if ids is non-empty, only those) and
// returns the tagged candidates.
func (s *Scanner) Run(ctx context.Context, reg *registry.Registry, ids []string) (*Result, error) {
	var agents []*registry.Agent
	if len(ids) > 0 {
		for _, id := range ids {
			if a, ok := reg.Find(id); ok {
				agents = append(agents, a)
			}
		}
	} else {
		agents = reg.Detected(s.opts.Env)
	}

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  []domain.Candidate
		errs []ScanError
		sem  = make(chan struct{}, s.opts.Workers)
	)

	for _, a := range agents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, comp := range a.Components {
			for _, tgt := range comp.Targets {
				tgt := tgt
				wg.Add(1)
				sem <- struct{}{}
				go func() {
					defer wg.Done()
					defer func() { <-sem }()
					cands, serr := s.scanTarget(ctx, a, comp, tgt)
					mu.Lock()
					out = append(out, cands...)
					if serr != nil {
						errs = append(errs, serr...)
					}
					mu.Unlock()
				}()
			}
		}
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Result{Candidates: out, Agents: agents, Errors: errs}, nil
}

// scanTarget resolves one Target against its agent home and produces zero
// or more candidates. A target may yield multiple candidates (e.g. a
// "contents" target on a dir with several top-level children, each judged
// by its own age).
func (s *Scanner) scanTarget(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target) ([]domain.Candidate, []ScanError) {
	if a.AbsHome == "" {
		return nil, nil
	}
	root := s.opts.Env.ResolveUnder(a.AbsHome, tgt.RelPath)

	fi, err := os.Stat(root)
	if err != nil {
		// Absent is not an error — the agent simply doesn't have this data.
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []ScanError{{Path: root, Err: err}}
	}

	// Judge the root itself first (protected name, extension, OS tree,
	// user exclusions).
	verdict, reason := s.guard.Judge(root, fi.ModTime(), sizeOf(fi))
	if verdict == safety.VerdictDenied {
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, true, reason)}, nil
	}

	switch tgt.Kind {
	case domain.TargetFile:
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, false, reason)}, nil

	case domain.TargetDirectory:
		// Size the whole subtree (links are skipped inside sizeTree).
		size, files, serr := s.sizeTree(root)
		fi = statWithSize(fi, size)
		c := s.candidate(a, comp, tgt, root, fi, false, reason)
		c.Files = files
		return []domain.Candidate{c}, serr

	case domain.TargetContents:
		return s.scanContents(ctx, a, comp, tgt, root, reason)

	default:
		// TargetGlob / TargetStaleVersions arrive in M2; for M0 we surface
		// the root as a single candidate so nothing is silently dropped.
		return []domain.Candidate{s.candidate(a, comp, tgt, root, fi, false, reason)}, nil
	}
}

// scanContents emits one candidate per top-level child of root, each sized
// and age-judged independently. This is what powers "clean sessions older
// than N days, project by project".
func (s *Scanner) scanContents(ctx context.Context, a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, root, rootReason string) ([]domain.Candidate, []ScanError) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, []ScanError{{Path: root, Err: err}}
	}

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		sem  = make(chan struct{}, s.opts.Workers)
		out  []domain.Candidate
		errs []ScanError
	)

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return out, errs
		}
		child := filepath.Join(root, e.Name())
		wg.Add(1)
		sem <- struct{}{}
		go func(name string, entryType fs.FileMode) {
			defer wg.Done()
			defer func() { <-sem }()

			var (
				size  int64
				files int
				mtime time.Time
				serr  []ScanError
			)
			switch {
			case entryType&fs.ModeSymlink != 0:
				// A link child: size the LINK only, never its target. This is
				// the same invariant sizeTree enforces; scanContents must
				// honor it too. os.Stat would follow the link and report the
				// target's (potentially huge) size — a real bug the tests
				// caught.
				if fi, err := os.Lstat(child); err == nil {
					size = sizeOf(fi)
					mtime = fi.ModTime()
				} else {
					serr = []ScanError{{Path: child, Err: err}}
				}
			case entryType.IsDir():
				size, files, serr = s.sizeTree(child)
			default:
				if fi, err := os.Stat(child); err == nil {
					size = sizeOf(fi)
					mtime = fi.ModTime()
				} else {
					serr = []ScanError{{Path: child, Err: err}}
				}
			}

			c := domain.Candidate{
				Key:          domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
				AgentName:    a.Name,
				AgentColor:   a.Color,
				Kind:         comp.Kind,
				ComponentID:  comp.ID,
				TargetID:     tgt.ID,
				ResolvedPath: child,
				DisplayPath:  displayPath(s.opts.Env, child),
				Risk:         tgt.Risk,
				Size:         size,
				Files:        files,
				ModTime:      mtime,
				Description:  tgt.Description,
			}
			s.finalize(&c, tgt, mtime, rootReason)

			mu.Lock()
			out = append(out, c)
			errs = append(errs, serr...)
			mu.Unlock()
		}(e.Name(), e.Type())
	}
	wg.Wait()
	return out, errs
}

// finalize applies the guard verdict and sets the derived fields: age
// bucket, selection default, and lock state.
func (s *Scanner) finalize(c *domain.Candidate, tgt domain.Target, mtime time.Time, reason string) {
	if !mtime.IsZero() {
		c.ModTime = mtime
	}
	c.AgeBucket = domain.BucketFor(s.opts.Now.Sub(c.ModTime))
	c.RunSafe = tgt.RunSafe

	// Structural lock: the risk tier itself forbids selection.
	if !c.Risk.Selectable() {
		c.Locked = true
		c.LockReason = reason
		c.Selected = false
		return
	}

	// Path-level guard.
	verdict, vreason := s.guard.Judge(c.ResolvedPath, c.ModTime, c.Size)
	switch verdict {
	case safety.VerdictDenied:
		c.Locked = true
		c.LockReason = vreason
		c.Selected = false
		return
	case safety.VerdictNeedsReview:
		c.LockReason = vreason
		c.Selected = false // never pre-select recent work
		return
	}

	// Normal selection default.
	c.Selected = c.Risk.DefaultSelected()
	if reason != "" {
		c.LockReason = reason
	}
}

// candidate builds a single candidate for a whole-directory or file target.
func (s *Scanner) candidate(a *registry.Agent, comp domain.AgentComponent, tgt domain.Target, path string, fi os.FileInfo, locked bool, reason string) domain.Candidate {
	c := domain.Candidate{
		Key:          domain.TargetKey{AgentID: a.ID, ComponentID: comp.ID, TargetID: tgt.ID},
		AgentName:    a.Name,
		AgentColor:   a.Color,
		Kind:         comp.Kind,
		ComponentID:  comp.ID,
		TargetID:     tgt.ID,
		ResolvedPath: path,
		DisplayPath:  displayPath(s.opts.Env, path),
		Risk:         tgt.Risk,
		Size:         sizeOf(fi),
		Files:        1,
		ModTime:      fi.ModTime(),
		Description:  tgt.Description,
	}
	s.finalize(&c, tgt, fi.ModTime(), reason)
	if locked {
		c.Locked = true
		if c.LockReason == "" {
			c.LockReason = reason
		}
		c.Selected = false
	}
	return c
}

// sizeTree returns (totalBytes, fileCount) for a directory, never following
// symlinks. Read errors on individual entries are collected, not fatal.
func (s *Scanner) sizeTree(root string) (int64, int, []ScanError) {
	var (
		size  int64
		files int
		errs  []ScanError
	)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, ScanError{Path: p, Err: err})
			return nil // keep walking siblings
		}
		// Never follow links. A link's own size counts, its target does not.
		if d.Type()&fs.ModeSymlink != 0 {
			if fi, serr := os.Lstat(p); serr == nil {
				size += sizeOf(fi)
				files++
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, serr := d.Info()
		if serr != nil {
			errs = append(errs, ScanError{Path: p, Err: serr})
			return nil
		}
		size += sizeOf(fi)
		files++
		return nil
	})
	if err != nil {
		errs = append(errs, ScanError{Path: root, Err: err})
	}
	return size, files, errs
}

func sizeOf(fi os.FileInfo) int64 {
	if fi == nil {
		return 0
	}
	if !fi.IsDir() {
		return fi.Size()
	}
	return 0
}

// statWithSize returns a FileInfo whose Size is overridden — used when we've
// computed a directory's recursive size and want it reflected in SizeOf.
type sizedInfo struct {
	os.FileInfo
	size int64
}

func (s sizedInfo) Size() int64 { return s.size }

func statWithSize(fi os.FileInfo, size int64) os.FileInfo { return sizedInfo{FileInfo: fi, size: size} }

// displayPath renders an absolute path back to "~"-relative form for the UI.
func displayPath(env paths.Env, abs string) string {
	if env.Home == "" {
		return abs
	}
	rel, err := filepath.Rel(env.Home, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return abs
	}
	return "~/" + filepath.ToSlash(rel)
}
