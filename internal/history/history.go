// Package history persists cleanup records so runs can be listed and undone.
//
// It is the undo ledger described in DESIGN.md §cleanup: every successful
// clean appends a CleanupRecord mapping each moved path to where it went, plus
// the window during which restore is possible. Undo reads the newest record and
// moves items back from the trash to their original paths.
//
// Storage is a single JSON-lines file under the app config dir (one record per
// line), which is trivially append-only, crash-safe (a partial last line is
// ignored), and human-inspectable. No database, no external dependency.
package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// Store persists cleanup records.
type Store struct {
	path string
}

// Open opens (creating if needed) the history store under dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{path: filepath.Join(dir, "history.jsonl")}, nil
}

// DefaultDir returns the per-user history directory, honoring the app's own
// config location (see DESIGN.md §appdir).
func DefaultDir(env configDir) string {
	return filepath.Join(env.Config(), "sensesearch")
}

// Append writes one record. It appends a single line so a crash mid-write
// cannot corrupt prior records.
func (s *Store) Append(rec domain.CleanupRecord) error {
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = f.Write(b)
	return err
}

// List returns all records, newest first. A malformed trailing line (from an
// interrupted write) is skipped rather than failing the whole read.
func (s *Store) List() ([]domain.CleanupRecord, error) {
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var out []domain.CleanupRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024) // records can be large
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec domain.CleanupRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue // skip a torn trailing line
		}
		out = append(out, rec)
	}
	// newest first
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Reversible reports whether a record is still within its undo window.
func Reversible(rec domain.CleanupRecord, now time.Time) bool {
	return now.Before(rec.ReversibleUntil)
}

// configDir is the subset of paths.Env the history store needs, declared here
// so tests can inject a temp dir without building a full Env.
type configDir interface {
	Config() string
}
