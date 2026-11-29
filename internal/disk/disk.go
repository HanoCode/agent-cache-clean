// Package disk reports free/total disk space for a path's filesystem.
//
// It is a tiny, testable I/O seam: policy and guard logic take a Report,
// they never call statfs directly. Platform implementations live behind build
// tags; tests inject a fake.
package disk

import "context"

// Report is a snapshot of disk capacity for the filesystem containing a path.
type Report struct {
	// Total is the filesystem capacity in bytes.
	Total uint64 `json:"total"`
	// Free is the free space available to the unprivileged user in bytes.
	Free uint64 `json:"free"`
	// Path is the path the report was taken for.
	Path string `json:"path"`
}

// Used returns bytes in use (Total - Free), clamped to 0.
func (r Report) Used() uint64 {
	if r.Free >= r.Total {
		return 0
	}
	return r.Total - r.Free
}

// UsedRatio returns Used/Total in [0,1]. Returns 0 when Total is 0.
func (r Report) UsedRatio() float64 {
	if r.Total == 0 {
		return 0
	}
	return float64(r.Used()) / float64(r.Total)
}

// FreeRatio returns Free/Total in [0,1]. Returns 0 when Total is 0.
func (r Report) FreeRatio() float64 {
	if r.Total == 0 {
		return 0
	}
	return float64(r.Free) / float64(r.Total)
}

// Low reports whether free space is below the given threshold ratio (0-1)
// OR below the given absolute floor in bytes. Either condition triggers.
func (r Report) Low(floorRatio float64, floorBytes uint64) bool {
	if r.Total == 0 {
		return false
	}
	if floorBytes > 0 && r.Free < floorBytes {
		return true
	}
	if floorRatio > 0 && r.FreeRatio() < floorRatio {
		return true
	}
	return false
}

// Stat reports disk usage for the filesystem containing path.
type Stat func(ctx context.Context, path string) (Report, error)
