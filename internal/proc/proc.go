// Package proc abstracts "which agent processes are running" behind an
// interface.
//
// Detection drives the running-process lock: if an agent is live, policy
// refuses to delete its non-RunSafe data (a scan/delete race would corrupt a
// session). The interface keeps process enumeration testable — the core is fed
// a fake proclist in tests rather than shelling out.
//
// Platform implementations are selected by build tag (proc_darwin.go,
// proc_windows.go); a test can supply a static Procs directly.
package proc

import "context"

// Procs reports running processes.
type Procs interface {
	// Running reports the set of process-name prefixes currently live,
	// matched (case-insensitively) against the supplied prefixes. It returns
	// the agent-level answer the policy layer needs: for each agent, is a
	// process whose name matches one of its prefixes running?
	//
	// Implementations must never require elevated privilege; if enumeration
	// fails they return an error and the caller treats the agent as "unknown"
	// (and policy then refuses rather than risk a race).
	Running(ctx context.Context, prefixes []string) (map[string]bool, error)
}

// Matcher is a pure helper the platform backends and tests both use: does any
// process name in live match any prefix? Matching is a case-insensitive
// substring on the process command line, mirroring cleanzo's normalization.
func Matcher(live []string, prefixes []string) map[string]bool {
	out := make(map[string]bool, len(prefixes))
	for _, p := range prefixes {
		out[p] = false
		for _, name := range live {
			if containsFold(name, p) {
				out[p] = true
				break
			}
		}
	}
	return out
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || indexOfFold(s, sub) >= 0
}

func indexOfFold(s, sub string) int {
	n, m := len(s), len(sub)
	if m == 0 {
		return 0
	}
	if m > n {
		return -1
	}
	for i := 0; i+m <= n; i++ {
		if equalFold(s[i:i+m], sub) {
			return i
		}
	}
	return -1
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
