package oobe

import (
	"testing"
	"time"

	"github.com/LinPr/sqltui/internal/data"
)

func TestSetGetTimeRange(t *testing.T) {
	b := &Backend{timeRange: 15}
	if got := b.GetTimeRange(); got != 15 {
		t.Fatalf("initial GetTimeRange = %d, want 15", got)
	}
	b.SetTimeRange(30)
	if got := b.GetTimeRange(); got != 30 {
		t.Fatalf("after SetTimeRange(30) = %d", got)
	}
	// Non-positive values are ignored.
	b.SetTimeRange(0)
	b.SetTimeRange(-5)
	if got := b.GetTimeRange(); got != 30 {
		t.Fatalf("non-positive SetTimeRange changed value to %d", got)
	}
}

func TestSetGetPage(t *testing.T) {
	b := &Backend{}
	b.SetPage(3)
	if got := b.GetPage(); got != 3 {
		t.Fatalf("GetPage = %d, want 3", got)
	}
	b.SetPage(0)
	if got := b.GetPage(); got != 0 {
		t.Fatalf("SetPage(0) = %d, want 0", got)
	}
	b.SetPage(7)
	b.SetPage(-1)
	if got := b.GetPage(); got != 7 {
		t.Fatalf("SetPage(-1) changed page to %d, want 7", got)
	}
}

func TestSetGetPageSize(t *testing.T) {
	b := &Backend{pageSize: 200}
	b.SetPageSize(50)
	if got := b.GetPageSize(); got != 50 {
		t.Fatalf("GetPageSize = %d, want 50", got)
	}
	b.SetPageSize(0)
	b.SetPageSize(-10)
	if got := b.GetPageSize(); got != 50 {
		t.Fatalf("non-positive SetPageSize changed value to %d", got)
	}
}

func TestSnapshotWindowLazyInitializes(t *testing.T) {
	b := &Backend{timeRange: 15}
	// Fresh backend has startUS == 0; snapshotWindow must initialize.
	start, end, _, _ := b.snapshotWindow()
	if start == 0 || end == 0 {
		t.Fatalf("window not initialized: start=%d end=%d", start, end)
	}
	if end <= start {
		t.Fatalf("end %d should be after start %d", end, start)
	}
	wantSpan := int64(15 * time.Minute / time.Microsecond)
	if got := end - start; got != wantSpan {
		t.Fatalf("window span = %d, want %d", got, wantSpan)
	}
}

func TestSnapshotWindowPreservesInitialized(t *testing.T) {
	b := &Backend{startUS: 100, endUS: 200, page: 4, pageSize: 25, timeRange: 15}
	start, end, page, pageSize := b.snapshotWindow()
	if start != 100 || end != 200 || page != 4 || pageSize != 25 {
		t.Fatalf("snapshot altered initialized state: %d %d %d %d", start, end, page, pageSize)
	}
}

func TestResetTimeWindowRecalculatesSpan(t *testing.T) {
	for _, minutes := range []int{1, 15, 60, 1440} {
		b := &Backend{timeRange: minutes}
		b.ResetTimeWindow()
		start, end, _, _ := b.snapshotWindow()
		wantSpan := int64(time.Duration(minutes) * time.Minute / time.Microsecond)
		if got := end - start; got != wantSpan {
			t.Errorf("timeRange %d: span = %d, want %d", minutes, got, wantSpan)
		}
	}
}

func TestMapDType(t *testing.T) {
	tests := []struct {
		oo   string
		want data.DType
	}{
		{"Int64", data.TypeInt},
		{"Int32", data.TypeInt},
		{"UInt64", data.TypeInt},
		{"Float64", data.TypeFloat},
		{"Float32", data.TypeFloat},
		{"Utf8", data.TypeString},
		{"String", data.TypeString},
		{"", data.TypeString},
		{"Boolean", data.TypeString},
	}
	for _, tt := range tests {
		if got := mapDType(tt.oo); got != tt.want {
			t.Errorf("mapDType(%q) = %v, want %v", tt.oo, got, tt.want)
		}
	}
}
