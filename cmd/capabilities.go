package cmd

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/LinPr/sqltui/internal/errcode"
)

type capabilityFlag struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Default string   `json:"default,omitempty"`
	Example string   `json:"example,omitempty"`
	Values  []string `json:"values,omitempty"`
}

type capabilityCommand struct {
	Name       string            `json:"name"`
	Summary    string            `json:"summary"`
	Flags      []capabilityFlag  `json:"flags"`
	Guardrails []string          `json:"guardrails,omitempty"`
	ExitCodes  map[string]string `json:"exit_codes"`
}

type capabilityError struct {
	Code      string `json:"code"`
	ExitCode  int    `json:"exit_code"`
	Hint      string `json:"hint"`
	Retryable bool   `json:"retryable"`
	Docs      string `json:"docs"`
}

type capabilitiesOutput struct {
	SchemaVersion    string              `json:"schema_version"`
	BinaryVersion    string              `json:"binary_version"`
	ConfigVersion    string              `json:"config_version"`
	MinConfigVersion string              `json:"min_config_version"`
	Commands         []capabilityCommand `json:"commands"`
	Limits           map[string]int      `json:"limits"`
	DialectsRef      string              `json:"dialects_ref"`
	Errors           []capabilityError   `json:"errors"`
}

var capabilityGuardrails = map[string][]string{
	"query":        {"readonly_ast", "db_readonly_session", "cost_limit", "pii_redaction"},
	"session":      {"readonly_ast", "db_readonly_session", "snapshot_or_warning", "pii_redaction"},
	"explain":      {"readonly_ast"},
	"schema":       {"readonly_ast"},
	"lint":         {"offline"},
	"dialects":     {"offline"},
	"doctor":       {"no_secret_output"},
	"engines":      {"frozen_schema"},
	"probe":        {"no_secret_output"},
	"dialectprobe": {"readonly_ast"},
	"plugin":       {"manifest_hash"},
}

var capabilityRequired = map[string][]string{
	"explain": {"--sql"},
	"lint":    {"--sql"},
}

func buildCapabilities() capabilitiesOutput {
	cmds := []capabilityCommand{}
	all := append([]*cobra.Command{rootCmd}, rootCmd.Commands()...)
	seen := map[string]bool{}
	for _, c := range all {
		name := c.Name()
		if seen[name] {
			continue
		}
		seen[name] = true
		flags := []capabilityFlag{}
		visit := func(f *cobra.Command) {
			f.Flags().VisitAll(func(fl *pflag.Flag) {
				if fl.Name == "help" {
					return
				}
				cf := capabilityFlag{Name: "--" + fl.Name, Type: fl.Value.Type(), Default: fl.DefValue}
				if fl.Value.Type() == "string" {
					cf.Example = "--" + fl.Name + " <" + fl.Value.Type() + ">"
				}
				if fl.Name == "redact" {
					cf.Values = []string{"off", "pii"}
				}
				flags = append(flags, cf)
			})
		}
		visit(c)
		rootCmd.PersistentFlags().VisitAll(func(fl *pflag.Flag) {
			if fl.Name == "help" {
				return
			}
			flags = append(flags, capabilityFlag{Name: "--" + fl.Name, Type: fl.Value.Type(), Default: fl.DefValue})
		})
		// de-duplicate inherited/global flags
		seenFlag := map[string]bool{}
		uniq := flags[:0]
		for _, f := range flags {
			if seenFlag[f.Name] {
				continue
			}
			seenFlag[f.Name] = true
			uniq = append(uniq, f)
		}
		flags = uniq
		sort.Slice(flags, func(i, j int) bool { return flags[i].Name < flags[j].Name })
		cmds = append(cmds, capabilityCommand{
			Name: name, Summary: c.Short, Flags: flags,
			Guardrails: capabilityGuardrails[name],
			ExitCodes:  map[string]string{"1": "usage", "2": "sql_rejected", "3": "execution_failed", "4": "timeout"},
		})
	}
	sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name < cmds[j].Name })
	errs := []capabilityError{}
	for code, info := range errcode.Registry {
		errs = append(errs, capabilityError{Code: code, ExitCode: info.Exit, Hint: info.Hint, Retryable: info.Retryable, Docs: "docs/errors.md#" + strings.ToLower(code)})
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Code < errs[j].Code })
	return capabilitiesOutput{
		SchemaVersion: "1", BinaryVersion: Version, ConfigVersion: "2", MinConfigVersion: "1",
		Commands:    cmds,
		Limits:      map[string]int{"max_rows_default": defaultQueryMaxRows, "max_rows_max": hardQueryMaxRows, "max_cell_bytes": defaultMaxCellBytes},
		DialectsRef: "sqltui dialects --format json", Errors: errs,
	}
}

var capabilitiesCmd = &cobra.Command{
	Use:           "capabilities",
	Short:         "机器可读的能力与命令清单（与 --help 同源）",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if format := strings.ToLower(strings.TrimSpace(capabilitiesFormat)); format != "" && format != "json" {
			return cliError(exitUsage, "用法错误: capabilities --format 只支持 json")
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		return enc.Encode(buildCapabilities())
	},
}

var capabilitiesFormat string

func init() {
	capabilitiesCmd.Flags().StringVar(&capabilitiesFormat, "format", "json", "output format (json)")
	rootCmd.AddCommand(capabilitiesCmd)
}
