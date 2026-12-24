package main

import (
	"reflect"
	"testing"
)

func TestPackageFor(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"github.com/LinPr/sqltui/internal/db/core/backend.go", "internal/db/core"},
		{"github.com/LinPr/sqltui/internal/db/core/backend_l1_test.go", "internal/db/core"},
		{"github.com/LinPr/sqltui/cmd/query.go", "cmd"},
		{"github.com/LinPr/sqltui/tools/coldstartcheck/main.go", "tools/coldstartcheck"},
		{"github.com/LinPr/sqltui/internal/readonly/readonly.go", "internal/readonly"},
		{"github.com/LinPr/sqltui/go.mod", ""},
		{"other/module/internal/db/core/backend.go", ""},
		{"github.com/LinPr/sqltui/", ""},
	}
	for _, tt := range tests {
		if got := packageFor(tt.path); got != tt.want {
			t.Errorf("packageFor(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestAvg(t *testing.T) {
	if got := avg(nil); got != 0 {
		t.Errorf("avg(nil) = %v, want 0", got)
	}
	if got := avg(map[string]float64{}); got != 0 {
		t.Errorf("avg(empty) = %v, want 0", got)
	}
	got := avg(map[string]float64{"a": 10, "b": 20, "c": 30})
	if got != 20 {
		t.Errorf("avg(10,20,30) = %v, want 20", got)
	}
	// Negative and fractional values average normally.
	if got := avg(map[string]float64{"a": -4, "b": 4}); got != 0 {
		t.Errorf("avg(-4,4) = %v, want 0", got)
	}
	if got := avg(map[string]float64{"a": 1.5}); got != 1.5 {
		t.Errorf("avg(1.5) = %v, want 1.5", got)
	}
}

func TestAvgFloat(t *testing.T) {
	if got := avgFloat(nil); got != 0 {
		t.Errorf("avgFloat(nil) = %v, want 0", got)
	}
	if got := avgFloat([]float64{}); got != 0 {
		t.Errorf("avgFloat(empty) = %v, want 0", got)
	}
	if got := avgFloat([]float64{10, 20, 30}); got != 20 {
		t.Errorf("avgFloat(10,20,30) = %v, want 20", got)
	}
	if got := avgFloat([]float64{1.5, 2.5}); got != 2 {
		t.Errorf("avgFloat(1.5,2.5) = %v, want 2", got)
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		got  float64
		min  float64
		want string
	}{
		{90, 80, ""},
		{80, 80, ""},
		{79.97, 80, ""}, // within the 0.05 epsilon
		{79.94, 80, "BELOW BASELINE"},
		{0, 0, ""},
	}
	for _, tt := range tests {
		if got := status(tt.got, tt.min); got != tt.want {
			t.Errorf("status(%v, %v) = %q, want %q", tt.got, tt.min, got, tt.want)
		}
	}
}

func TestSortedKeys(t *testing.T) {
	if got := sortedKeys(nil); len(got) != 0 {
		t.Errorf("sortedKeys(nil) = %v, want empty", got)
	}
	got := sortedKeys(map[string]float64{"z": 1, "a": 2, "m": 3})
	want := []string{"a", "m", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sortedKeys = %v, want %v", got, want)
	}
	single := sortedKeys(map[string]float64{"only": 1})
	if !reflect.DeepEqual(single, []string{"only"}) {
		t.Errorf("sortedKeys single = %v, want [only]", single)
	}
}
