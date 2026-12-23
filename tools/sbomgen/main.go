// sbomgen writes a deterministic Go module SBOM for supply-chain gates.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
)

type modInfo struct {
	Path    string `json:"Path"`
	Version string `json:"Version"`
	Sum     string `json:"Sum"`
}

type dep struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Sum     string `json:"sum,omitempty"`
}

type sbom struct {
	SchemaVersion string `json:"schema_version"`
	Module        string `json:"module"`
	Dependencies  []dep  `json:"dependencies"`
}

func main() {
	out := flag.String("out", "sbom.json", "output path")
	flag.Parse()
	cmd := exec.Command("go", "list", "-m", "-json", "all")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "sbomgen: go list failed: %v\n%s\n", err, stderr.String())
		os.Exit(1)
	}
	dec := json.NewDecoder(&stdout)
	deps := make([]dep, 0, 128)
	for dec.More() {
		var m modInfo
		if err := dec.Decode(&m); err != nil {
			fmt.Fprintf(os.Stderr, "sbomgen: decode: %v\n", err)
			os.Exit(1)
		}
		if m.Path == "" {
			continue
		}
		deps = append(deps, dep{Path: m.Path, Version: m.Version, Sum: m.Sum})
	}
	sort.Slice(deps, func(i, j int) bool {
		if deps[i].Path == deps[j].Path {
			return deps[i].Version < deps[j].Version
		}
		return deps[i].Path < deps[j].Path
	})
	s := sbom{SchemaVersion: "1", Module: "github.com/LinPr/sqltui", Dependencies: deps}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "sbomgen:", err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(*out, raw, 0644); err != nil {
		fmt.Fprintln(os.Stderr, "sbomgen:", err)
		os.Exit(1)
	}
	fmt.Printf("sbom written: %s (%d modules)\n", *out, len(deps))
}
