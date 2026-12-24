package main

import (
	"math"
	"sort"
	"testing"
)

func TestPercentileEmpty(t *testing.T) {
	if got := percentile(nil, 0.95); got != 0 {
		t.Fatalf("empty percentile = %f, want 0", got)
	}
	if got := percentile([]float64{}, 0.5); got != 0 {
		t.Fatalf("empty percentile = %f, want 0", got)
	}
}

func TestPercentileBasic(t *testing.T) {
	sorted := []float64{1, 2, 3, 4, 5}
	cases := []struct {
		p    float64
		want float64
	}{
		{0.0, 1}, // idx = ceil(0)-1 = -1 -> clamped to 0
		{0.5, 3}, // idx = ceil(2.5)-1 = 3-1 = 2 -> sorted[2] = 3
		{1.0, 5}, // idx = ceil(5)-1 = 5-1 = 4 -> sorted[4] = 5
	}
	for _, tc := range cases {
		got := percentile(sorted, tc.p)
		if got != tc.want {
			t.Errorf("percentile(%v, %v) = %v, want %v", sorted, tc.p, got, tc.want)
		}
	}
}

func TestPercentileClampsHighP(t *testing.T) {
	sorted := []float64{10, 20, 30}
	// p=2.0 -> idx = ceil(6)-1 = 5 -> clamped to 2 -> 30
	if got := percentile(sorted, 2.0); got != 30 {
		t.Fatalf("high p clamp = %f, want 30", got)
	}
	if got := percentile(sorted, -1.0); got != 10 {
		t.Fatalf("negative p clamp = %f, want 10", got)
	}
}

func TestPercentileSingleElement(t *testing.T) {
	sorted := []float64{42}
	for _, p := range []float64{0.0, 0.5, 1.0} {
		if got := percentile(sorted, p); got != 42 {
			t.Errorf("single element percentile(%v) = %f, want 42", p, got)
		}
	}
}

func TestPercentileP95(t *testing.T) {
	sorted := make([]float64, 30)
	for i := range sorted {
		sorted[i] = float64(i + 1)
	}
	// ceil(0.95*30)=ceil(28.5)=29 -> idx=28 -> sorted[28]=29
	if got := percentile(sorted, 0.95); got != 29 {
		t.Fatalf("p95 = %f, want 29", got)
	}
	// Also verify with sorted input (sorted is already sorted).
	sort.Float64s(sorted)
	if got := percentile(sorted, 0.95); got != 29 {
		t.Fatalf("p95 sorted = %f, want 29", got)
	}
}

func TestPercentileNaNInf(t *testing.T) {
	sorted := []float64{1, 2, 3}
	// NaN p -> ceil(NaN)=NaN -> int(NaN)=0 -> idx=-1 -> clamped 0 -> 1
	// This is documented behavior; just ensure no panic.
	got := percentile(sorted, math.NaN())
	if math.IsNaN(got) {
		t.Fatalf("NaN p returned NaN")
	}
	// Inf p -> ceil(Inf)=Inf -> int(Inf) overflows? Actually int(math.Inf(1)) is undefined-ish.
	// Just ensure no panic.
	_ = percentile(sorted, math.Inf(1))
	_ = percentile(sorted, math.Inf(-1))
}
