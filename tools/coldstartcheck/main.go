// coldstartcheck compares process cold-start P95 against testdata/golden/coldstart.json.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

type baselineRow struct {
	Cmd string  `json:"cmd"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	Max float64 `json:"max"`
}

type resultRow struct {
	Cmd      string  `json:"cmd"`
	P50      float64 `json:"p50"`
	P95      float64 `json:"p95"`
	Max      float64 `json:"max"`
	Baseline float64 `json:"baseline_p95"`
	DeltaPct float64 `json:"delta_pct"`
	Pass     bool    `json:"pass"`
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func runOnce(bin string, args []string) (float64, error) {
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "SQLTUI_HISTORY=off")
	start := time.Now()
	if err := cmd.Run(); err != nil {
		return 0, err
	}
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}

func main() {
	bin := flag.String("bin", "./sqltui", "path to sqltui binary")
	baselinePath := flag.String("baseline", "testdata/golden/coldstart.json", "baseline JSON")
	runs := flag.Int("runs", 30, "samples per command")
	maxRegression := flag.Float64("max-regression", 0.20, "allowed P95 regression ratio (0.20 = +20%)")
	flag.Parse()
	if runtime.GOOS == "windows" && filepath.Ext(*bin) == "" {
		*bin += ".exe"
	}
	raw, err := os.ReadFile(*baselinePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coldstartcheck: read baseline:", err)
		os.Exit(1)
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var base []baselineRow
	if err := json.Unmarshal(raw, &base); err != nil {
		fmt.Fprintln(os.Stderr, "coldstartcheck: parse baseline:", err)
		os.Exit(1)
	}
	db := filepath.Join(os.TempDir(), "sqltui-coldstart.db")
	if err := os.WriteFile(db, nil, 0600); err != nil {
		fmt.Fprintln(os.Stderr, "coldstartcheck: temp db:", err)
		os.Exit(1)
	}
	argsByCmd := map[string][]string{
		"engines": {"engines"},
		"version": {"version", "--format", "json"},
		"query":   {"query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT 1"},
	}
	var rows []resultRow
	failed := false
	for _, b := range base {
		args, ok := argsByCmd[b.Cmd]
		if !ok {
			fmt.Fprintf(os.Stderr, "coldstartcheck: unknown baseline command %q\n", b.Cmd)
			os.Exit(1)
		}
		samples := make([]float64, 0, *runs)
		for i := 0; i < *runs; i++ {
			ms, err := runOnce(*bin, args)
			if err != nil {
				fmt.Fprintf(os.Stderr, "coldstartcheck: %s failed: %v\n", b.Cmd, err)
				os.Exit(1)
			}
			samples = append(samples, ms)
		}
		sort.Float64s(samples)
		p50 := percentile(samples, 0.50)
		p95 := percentile(samples, 0.95)
		limit := b.P95 * (1 + *maxRegression)
		pass := p95 <= limit
		if !pass {
			failed = true
		}
		delta := 0.0
		if b.P95 > 0 {
			delta = (p95 - b.P95) / b.P95 * 100
		}
		rows = append(rows, resultRow{Cmd: b.Cmd, P50: p50, P95: p95, Max: samples[len(samples)-1], Baseline: b.P95, DeltaPct: delta, Pass: pass})
		fmt.Printf("%-8s p50=%.1fms p95=%.1fms baseline_p95=%.1fms delta=%+.1f%% limit=%.1fms pass=%v\n",
			b.Cmd, p50, p95, b.P95, delta, limit, pass)
	}
	report, _ := json.MarshalIndent(rows, "", "  ")
	_ = os.WriteFile("coldstart-report.json", append(report, '\n'), 0644)
	if failed {
		fmt.Fprintln(os.Stderr, "coldstartcheck: P95 regression exceeds threshold")
		os.Exit(1)
	}
}
