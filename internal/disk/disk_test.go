package disk

import (
	"context"
	"testing"
)

func TestReportRatios(t *testing.T) {
	r := Report{Total: 100, Free: 25, Path: "/"}
	if got := r.Used(); got != 75 {
		t.Fatalf("Used = %d, want 75", got)
	}
	if got := r.UsedRatio(); got != 0.75 {
		t.Fatalf("UsedRatio = %v, want 0.75", got)
	}
	if got := r.FreeRatio(); got != 0.25 {
		t.Fatalf("FreeRatio = %v, want 0.25", got)
	}
}

func TestReportZeroTotal(t *testing.T) {
	var r Report
	if r.UsedRatio() != 0 || r.FreeRatio() != 0 || r.Used() != 0 {
		t.Fatalf("zero-total report should return zero ratios/used: %+v", r)
	}
	if r.Low(0.1, 1024) {
		t.Fatal("zero-total report should not be considered low")
	}
}

func TestReportLow(t *testing.T) {
	r := Report{Total: 100, Free: 5} // 5% free
	if !r.Low(0.10, 0) {
		t.Fatal("5% free should be low at 10% ratio threshold")
	}
	if r.Low(0.01, 0) {
		t.Fatal("5% free should not be low at 1% ratio threshold")
	}
	if !r.Low(0, 10) {
		t.Fatal("5 bytes free should be low at 10-byte floor")
	}
	if r.Low(0, 4) {
		t.Fatal("5 bytes free should not be low at 4-byte floor")
	}
}

func TestDefaultStat(t *testing.T) {
	stat := Default()
	if stat == nil {
		t.Fatal("Default() returned nil")
	}
	r, err := stat(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("stat tempdir: %v", err)
	}
	if r.Total == 0 {
		t.Fatal("Total should be > 0 for a real filesystem")
	}
	if r.Free > r.Total {
		t.Fatalf("Free %d > Total %d", r.Free, r.Total)
	}
}
