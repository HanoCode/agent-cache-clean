package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/clean"
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/history"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// cmdUndo reverses the most recent reversible cleanup by moving each item
// back from its trashed location to its original path. It does NOT delete
// anything; it only renames trashed items back into place.
func cmdUndo(args []string) int {
	fs := flag.NewFlagSet("undo", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	id := fs.String("id", "", "record id to undo (default: newest reversible)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	env := paths.OS()
	store, err := history.Open(history.DefaultDir(env))
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: history open failed: %v\n", err)
		return 4
	}
	recs, err := store.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: history read failed: %v\n", err)
		return 4
	}
	now := time.Now()
	var target domain.CleanupRecord
	found := false
	for _, r := range recs {
		if *id != "" && r.ID != *id {
			continue
		}
		if !history.Reversible(r, now) {
			continue
		}
		target = r
		found = true
		break
	}
	if !found {
		if *id != "" {
			fmt.Fprintf(os.Stderr, "sensesearch: no reversible record with id %q\n", *id)
		} else {
			fmt.Fprintln(os.Stderr, "sensesearch: no reversible cleanup to undo")
		}
		return 4
	}

	ex := clean.New(trash.New())
	rep := ex.Undo(target)
	return emitUndoReport(target.ID, rep)
}

func emitUndoReport(id string, rep *clean.UndoReport) int {
	out := map[string]any{
		"recordId": id,
		"restored": rep.Restored,
		"missing":  rep.Missing,
	}
	fails := make([]map[string]string, 0, len(rep.Failed))
	for _, f := range rep.Failed {
		fails = append(fails, map[string]string{"path": f.Path, "err": f.Err.Error()})
	}
	out["failed"] = fails
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: encode failed: %v\n", err)
		return 4
	}
	return 0
}
