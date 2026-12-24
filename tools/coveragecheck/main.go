// Command coveragecheck measures per-package test coverage and compares it
// against the thresholds in testdata/golden/coverage_baseline.json.
//
// Usage:
//
//	go run ./tools/coveragecheck [-baseline path] [-tolerance N]
//
// It runs `go test -covermode=atomic -coverprofile` over all packages, then
// parses `go tool cover -func` output for per-package coverage percentages.
// Exits non-zero if any tracked package falls below its baseline minus the
// tolerance (default 0).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type baseline struct {
	SchemaVersion string             `json:"schema_version"`
	GeneratedAt   string             `json:"generated_at"`
	Packages      map[string]float64 `json:"packages"`
	Overall       float64            `json:"overall"`
	Threshold     float64            `json:"threshold"`
}

type result struct {
	Package string
	Cover   float64
}

var covLineRe = regexp.MustCompile(`^(.*?)\.go:\d+[^\d]*([\d.]+)%$`)

func main() {
	baselinePath := flag.String("baseline", "testdata/golden/coverage_baseline.json", "path to coverage baseline JSON")
	tolerance := flag.Float64("tolerance", 0, "allowed regression in percentage points")
	flag.Parse()

	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	blPath := filepath.Join(root, *baselinePath)
	raw, err := os.ReadFile(blPath)
	if err != nil {
		fail(fmt.Errorf("read baseline: %w", err))
	}
	var bl baseline
	if err := json.Unmarshal(raw, &bl); err != nil {
		fail(fmt.Errorf("parse baseline: %w", err))
	}

	out := filepath.Join(root, "coverage.out")
	if err := runCoverage(root, out); err != nil {
		fail(err)
	}
	defer os.Remove(out)

	results, err := parseCoverage(out)
	if err != nil {
		fail(err)
	}
	pkgResults := make(map[string]float64)
	for _, r := range results {
		pkgResults[r.Package] = r.Cover
	}
	overall := avg(pkgResults)

	var failed []string
	for pkg, base := range bl.Packages {
		got, ok := pkgResults[pkg]
		if !ok {
			failed = append(failed, fmt.Sprintf("%s: not measured (no coverage data)", pkg))
			continue
		}
		min := base - *tolerance
		// Epsilon for float noise: a measured 68.05 prints as 68.1% but is
		// technically below 68.1. Treat within 0.05 as equal.
		if got < min-0.05 {
			failed = append(failed, fmt.Sprintf("%s: %.1f%% < baseline %.1f%% (tolerance %.1f%%)", pkg, got, base, *tolerance))
		}
	}
	minOverall := bl.Overall - *tolerance
	if overall < minOverall-0.05 {
		failed = append(failed, fmt.Sprintf("overall: %.1f%% < baseline %.1f%% (tolerance %.1f%%)", overall, bl.Overall, *tolerance))
	}

	fmt.Printf("coverage check: overall %.1f%% (baseline %.1f%%, threshold %.1f%%, tolerance %.1f%%)\n", overall, bl.Overall, bl.Threshold, *tolerance)
	for _, pkg := range sortedKeys(pkgResults) {
		base, has := bl.Packages[pkg]
		if has {
			fmt.Printf("  %-40s %.1f%% (baseline %.1f%%) %s\n", pkg, pkgResults[pkg], base, status(pkgResults[pkg], base-*tolerance))
		} else {
			fmt.Printf("  %-40s %.1f%% (not in baseline)\n", pkg, pkgResults[pkg])
		}
	}

	if len(failed) > 0 {
		fmt.Println("FAIL: coverage regression detected:")
		for _, f := range failed {
			fmt.Println("  -", f)
		}
		os.Exit(1)
	}
	fmt.Println("OK: coverage meets baseline")
}

func runCoverage(root, outFile string) error {
	cmd := exec.Command("go", "test", "-covermode=atomic", "-coverprofile="+outFile, "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go test -cover: %w\n%s", err, stderr.String())
	}
	return nil
}

func parseCoverage(outFile string) ([]result, error) {
	cmd := exec.Command("go", "tool", "cover", "-func="+outFile)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go tool cover: %w", err)
	}

	pkgMap := make(map[string][]float64)
	for _, line := range strings.Split(out.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "total:") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		pathCol := fields[0]
		pctStr := strings.TrimSuffix(fields[len(fields)-1], "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			continue
		}
		colon := strings.LastIndex(pathCol, ":")
		if colon < 0 {
			continue
		}
		filePath := pathCol[:colon]
		pkg := packageFor(filePath)
		if pkg == "" {
			continue
		}
		pkgMap[pkg] = append(pkgMap[pkg], pct)
	}

	var results []result
	for pkg, pcts := range pkgMap {
		results = append(results, result{Package: pkg, Cover: avgFloat(pcts)})
	}
	return results, nil
}

// packageFor extracts the package path (internal/pkg, cmd, tools/...) from a
// coverage file path. Paths use "/" separators even on Windows.
func packageFor(filePath string) string {
	modPrefix := "github.com/LinPr/sqltui/"
	idx := strings.Index(filePath, modPrefix)
	if idx < 0 {
		return ""
	}
	rel := filePath[idx+len(modPrefix):]
	// Strip the file name: everything after the last "/" is the file.
	rel = strings.TrimSuffix(rel, filepath.Base(rel))
	rel = strings.TrimRight(rel, "/")
	if rel == "" {
		return ""
	}
	// Only track top-level package groups we care about.
	for _, root := range []string{"internal", "cmd", "tools"} {
		parts := strings.Split(rel, "/")
		if len(parts) > 0 && parts[0] == root {
			return strings.Join(parts, "/")
		}
	}
	return ""
}

func avg(m map[string]float64) float64 {
	if len(m) == 0 {
		return 0
	}
	var s float64
	for _, v := range m {
		s += v
	}
	return s / float64(len(m))
}

func avgFloat(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	var s float64
	for _, v := range vs {
		s += v
	}
	return s / float64(len(vs))
}

func status(got, min float64) string {
	if got < min-0.05 {
		return "BELOW BASELINE"
	}
	return ""
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "coveragecheck:", err)
	os.Exit(1)
}
