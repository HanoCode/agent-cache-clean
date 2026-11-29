package engine

import (
	"path"
	"sort"
	"strings"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// StorageNode is one node of the storage-occupancy tree. Mirrors
// docs/STORAGE_MAP.md §2 and web/src/types.ts StorageNode — the single
// contract between the Go engine and the React treemap.
//
// size is the node's OWN bytes plus all descendants' (a directory rollup), so a
// parent's area is always the sum of its children. risk propagates the highest
// (most dangerous) risk among descendants upward so the treemap can color a
// whole subtree by its worst case.
type StorageNode struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Path      string        `json:"path"`
	Size      int64         `json:"size"`
	FileCount int           `json:"fileCount"`
	Children  []StorageNode `json:"children"`
	Agent     string        `json:"agent"`
	Kind      string        `json:"kind"`
	Risk      string        `json:"risk"`
	Locked    bool          `json:"locked"`
}

// Aggregate rebuilds the flat candidate list into a storage tree by splitting
// each candidate's display path into segments and nesting them under a shared
// root. Sizes roll up parent-ward and risk propagates the highest tier up, so
// the frontend treemap can color and size every rectangle from this one tree.
//
// The root is a synthetic "AI 相关占用" node (the tool's focus), not the whole
// disk — the spec (STORAGE_MAP.md §4) deliberately avoids showing irrelevant
// system files first.
func Aggregate(cands []domain.Candidate) StorageNode {
	root := StorageNode{
		ID:   "root",
		Name: "AI 相关占用",
		Path: "~",
		Risk: string(domain.RiskUnknown),
	}

	for _, c := range cands {
		// Walk the display path's segments, creating intermediate nodes as
		// needed. DisplayPath is "~/.codex/computer-use/old.bin" style — the
		// "~" prefix is stripped and each "/" segment becomes a level.
		segs := splitDisplayPath(c.DisplayPath)
		if len(segs) == 0 {
			// Fall back to a single node keyed by the resolved path.
			segs = []string{path.Base(c.ResolvedPath)}
		}
		cur := &root
		for i, seg := range segs {
			child := cur.findChild(seg)
			if child == nil {
				childPath := strings.TrimSuffix(cur.Path, "/") + "/" + seg
				if cur.Path == "~" {
					childPath = "~/" + seg
				}
				cur.Children = append(cur.Children, StorageNode{
					ID:   cur.ID + "." + seg,
					Name: seg,
					Path: childPath,
					Risk: string(domain.RiskUnknown),
				})
				child = &cur.Children[len(cur.Children)-1]
			}
			_ = i
			cur = child
		}
		// cur is now the leaf representing this candidate.
		cur.Size += c.Size
		cur.FileCount += c.Files
		cur.Agent = c.AgentName
		cur.Kind = string(c.Kind)
		cur.Risk = string(c.Risk)
		if c.Locked {
			cur.Locked = true
		}
	}

	rollup(&root)
	sortChildren(&root)
	return root
}

// splitDisplayPath breaks "~/.codex/computer-use/" into segments, dropping the
// leading "~" and empty pieces from trailing slashes.
func splitDisplayPath(p string) []string {
	p = strings.TrimPrefix(p, "~")
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// findChild returns the existing child with the given name, or nil.
func (n *StorageNode) findChild(name string) *StorageNode {
	for i := range n.Children {
		if n.Children[i].Name == name {
			return &n.Children[i]
		}
	}
	return nil
}

// rollup sums each node's size/filecount over its descendants and propagates
// the highest risk + any locked flag upward. Size set at the leaf is preserved;
// internal nodes accumulate from children.
func rollup(n *StorageNode) (int64, int, domain.Risk, bool) {
	var size int64
	var files int
	worst := domain.RiskUnknown
	locked := n.Locked

	for i := range n.Children {
		c := &n.Children[i]
		cs, cf, cr, cl := rollup(c)
		size += cs
		files += cf
		locked = locked || cl
		if riskRank(cr) > riskRank(worst) {
			worst = cr
		}
	}
	size += n.Size
	files += n.FileCount
	n.Size = size
	n.FileCount = files
	n.Locked = locked
	// A node with its own explicit risk (a leaf candidate) keeps it if it ranks
	// higher than its children's propagated risk.
	if own := domain.Risk(n.Risk); riskRank(own) > riskRank(worst) {
		worst = own
	}
	n.Risk = string(worst)
	return size, files, worst, locked
}

// riskRank orders risk tiers by severity for upward propagation. Higher rank =
// more dangerous; unknown ranks lowest so a real classification always wins.
func riskRank(r domain.Risk) int {
	switch r {
	case domain.RiskProtected:
		return 5
	case domain.RiskSensitive:
		return 4
	case domain.RiskRegret:
		return 3
	case domain.RiskConfirm:
		return 2
	case domain.RiskSafe:
		return 1
	default: // unknown
		return 0
	}
}

// sortChildren orders each level by size descending so the treemap lays out the
// biggest occupant first (squarify prefers that for near-square rectangles).
func sortChildren(n *StorageNode) {
	sort.SliceStable(n.Children, func(i, j int) bool {
		return n.Children[i].Size > n.Children[j].Size
	})
	for i := range n.Children {
		sortChildren(&n.Children[i])
	}
}
