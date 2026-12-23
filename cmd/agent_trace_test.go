package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type traceFile []struct {
	Name  string `yaml:"name"`
	Steps []struct {
		Args     []string `yaml:"args"`
		Exit     int      `yaml:"exit"`
		Contains []string `yaml:"contains"`
	} `yaml:"steps"`
}

func TestAgentTraceReplay(t *testing.T) {
	root := repoRootForSchema(t)
	dir := filepath.Join(root, "testdata", "agent_traces")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("agent_traces missing: %v", err)
	}
	bin := v6TestBinary(t)
	db := filepath.Join(t.TempDir(), "trace.db")
	if err := os.WriteFile(db, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// Seed table t for trace steps.
	seed := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT 1")
	_ = seed.Run()
	found := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		found++
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var tf traceFile
		if err := yaml.Unmarshal(raw, &tf); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		for _, tr := range tf {
			for si, step := range tr.Steps {
				args := make([]string, len(step.Args))
				for i, a := range step.Args {
					args[i] = strings.ReplaceAll(a, "${DB}", db)
				}
				cmd := exec.Command(bin, args...)
				out, err := cmd.CombinedOutput()
				exit := 0
				if ee, ok := err.(*exec.ExitError); ok {
					exit = ee.ExitCode()
				} else if err != nil {
					exit = -1
				}
				if exit != step.Exit {
					t.Errorf("%s/%s step %d exit=%d want %d out=%s", e.Name(), tr.Name, si, exit, step.Exit, out)
				}
				for _, want := range step.Contains {
					if !strings.Contains(string(out), want) {
						t.Errorf("%s/%s step %d missing %q in %s", e.Name(), tr.Name, si, want, out)
					}
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("no agent trace yaml found")
	}
	_ = runtime.GOOS
}
