package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/reader"
)

// fileFlags holds parsing options for file mode; wired to reader.Options.
type fileFlags struct {
	format          string
	separator       string
	quote           string
	noHeader        bool
	ignoreErrors    bool
	inferSchema     string
	inferTypes      []string
	truncateRagged  bool
	widths          []int
	separatorLength int
	noFlexibleWidth bool
	key             string
	multiparts      []string
	maxBytes        int64
	maxRows         int
}

const (
	// defaultMaxLoadBytes: sources larger than this are not fully
	// materialized — full in-memory load is the documented OOM path for
	// GB-scale files. Paged formats load a bounded, visibly-named preview;
	// others fail with advice instead of dying mid-load.
	defaultMaxLoadBytes = 1 << 30 // 1 GiB
	// defaultMaxPreviewRows bounds the preview window for oversized sources.
	defaultMaxPreviewRows = 200_000
)

var flags fileFlags

// Version is set at build time via -ldflags.
var Version = "dev"

var rootCmd = &cobra.Command{
	Use:     "sqltui [files...]",
	Version: Version,
	Short:   "Terminal viewer and SQL workbench for tabular data and databases",
	Long: `sqltui is a terminal UI for browsing and querying tabular data.

There are two ways to use it:

  Files    Pass data files (or "-" for stdin, or an http(s) URL) directly.
           Supported formats: csv, tsv, dsv, json, jsonl, parquet, excel,
           fwf, logfmt, markdown, html — and sqlite database files
           (.db/.sqlite), whose tables all open at once. Every table becomes
           a tab you can filter, sort, search and query with SQL through the
           embedded engine.

  Servers  Use a subcommand (mysql, postgres, redis) only for server
           databases that need connection credentials. A connection form
           opens first, then you browse the live schema and run statements
           against the server.`,
	Example: `  # open a csv file
  sqltui data.csv

  # several files at once — one tab per table
  sqltui a.csv b.parquet c.xlsx

  # sqlite database files are just files — no subcommand needed
  sqltui app.db

  # read csv from stdin
  cat data.csv | sqltui -

  # open a remote file
  sqltui https://example.com/data.csv

  # force a format when the file extension is misleading
  sqltui export.txt --format csv

  # connect to a MySQL server (opens a connection form)
  sqltui mysql`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runFileMode(args)
	},
}

func init() {
	f := rootCmd.Flags()
	f.StringVarP(&flags.format, "format", "f", "", "input format, overriding file-extension detection: "+
		"csv, tsv, dsv, json, jsonl, parquet, fwf, sqlite, excel, logfmt, markdown, html")
	f.StringVar(&flags.separator, "separator", ",", "field separator (dsv only; csv and tsv have fixed separators)")
	f.StringVar(&flags.quote, "quote-char", `"`, "quote character (csv/tsv/dsv only)")
	f.BoolVar(&flags.noHeader, "no-header", false, "treat the first row as data, not column names (csv/tsv/dsv/fwf/excel)")
	f.BoolVar(&flags.ignoreErrors, "ignore-errors", false, "drop unparsable rows instead of failing (any format)")
	f.StringVar(&flags.inferSchema, "infer-schema", "safe", "column type inference for text formats: no, fast, safe")
	f.StringSliceVar(&flags.inferTypes, "infer-types", []string{"int", "float"},
		"types the inference may produce (text formats): all, int, float, boolean, date, datetime")
	f.BoolVar(&flags.truncateRagged, "truncate-ragged-lines", false, "truncate rows longer than the header (csv/tsv/dsv only)")
	f.IntSliceVar(&flags.widths, "widths", nil, "explicit column widths (fwf only)")
	f.IntVar(&flags.separatorLength, "separator-length", 1, "number of characters between columns (fwf only)")
	f.BoolVar(&flags.noFlexibleWidth, "no-flexible-width", false, "enforce strict column widths (fwf only)")
	f.StringVar(&flags.key, "sqlite-key", "", "decryption key for encrypted database files (sqlite only)")
	f.StringSliceVar(&flags.multiparts, "multiparts", nil, "concatenate these files vertically into a single table (any format)")
	f.Int64Var(&flags.maxBytes, "max-bytes", defaultMaxLoadBytes,
		"sources larger than this are not loaded whole: paged formats (csv/tsv/dsv) open a bounded preview, others fail")
	f.IntVar(&flags.maxRows, "max-rows", defaultMaxPreviewRows,
		"maximum rows loaded from an oversized source (its preview window)")
}

type structuredError struct {
	Code      string `json:"code"`
	ExitCode  int    `json:"exit_code"`
	Hint      string `json:"hint"`
	Retryable bool   `json:"retryable"`
	Message   string `json:"message"`
}

func errorJSONRequested() bool {
	for i, a := range os.Args[1:] {
		if a == "--format=json" {
			return true
		}
		if a == "--format" && i+1 < len(os.Args)-1 {
			return strings.EqualFold(os.Args[i+2], "json")
		}
		if a == "--format=ndjson" || a == "--format=csv" {
			// 非 json 结果格式不要求结构化错误。
			continue
		}
	}
	return false
}

func splitErrorCode(msg string) (code, body string) {
	if hasErrorCodePrefix(msg) {
		end := strings.IndexByte(msg, ']')
		code = msg[1:end]
		body = strings.TrimSpace(msg[end+1:])
		return code, body
	}
	return "ERROR", msg
}

func errorHintAndRetry(code string) (string, bool) {
	switch code {
	case "MISSING_ENV":
		return "设置 SQLTUI_DSN_<ENGINE> 环境变量后重试", false
	case "DRIVER_MISSING":
		return "安装对应插件或重新构建后重试", false
	case "CONNECT_REFUSED":
		return "检查数据库服务与网络，可原样重试 1 次", true
	case "AUTH_FAILED":
		return "检查环境变量中的账号密码", false
	case "SQL_REJECTED":
		return "改写为只读 SQL 后重试", false
	case "UNKNOWN_TABLE":
		return "先执行 sqltui schema 确认表名", false
	case "TIMEOUT":
		return "检查连接或缩小查询范围", false
	case "USAGE", "NO_TTY":
		return "检查命令行参数；非交互环境请改用 query/schema", false
	case "QUERY_FAILED":
		return "修正 SQL 语法或权限后重试", false
	case "PLUGIN_UNTRUSTED":
		return "使用受信插件清单中的官方插件", false
	case "TOO_MANY_COLUMNS", "CELL_TOO_LARGE":
		return "缩小查询列数或单元格大小（--max-columns / --max-cell-bytes）", false
	default:
		return "查看错误信息并修正", false
	}
}

func emitStructuredError(err error, exitCode int) {
	code, body := splitErrorCode(err.Error())
	if exitCode == 1 && !hasErrorCodePrefix(err.Error()) {
		code = "USAGE"
	}
	hint, retry := errorHintAndRetry(code)
	payload := structuredError{Code: code, ExitCode: exitCode, Hint: hint, Retryable: retry, Message: body}
	enc := json.NewEncoder(os.Stderr)
	enc.SetEscapeHTML(false)
	if encErr := enc.Encode(payload); encErr != nil {
		fmt.Fprintln(os.Stderr, err.Error())
	}
}

// Execute runs the CLI.
func Execute() {
	initConsoleUTF8()
	if err := rootCmd.Execute(); err != nil {
		if errorJSONRequested() {
			if ee, ok := err.(*exitError); ok {
				emitStructuredError(ee, ee.code)
				os.Exit(ee.code)
			}
			emitStructuredError(err, 1)
			os.Exit(1)
		}
		if ee, ok := err.(*exitError); ok {
			fmt.Fprintln(os.Stderr, ee.msg)
			os.Exit(ee.code)
		}
		msg := err.Error()
		if !hasErrorCodePrefix(msg) {
			msg = "[ERROR] " + msg
		}
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
}

// readerOptions converts CLI flags into reader options.
func readerOptions() (reader.Options, error) {
	opt := reader.DefaultOptions()
	if flags.format != "" {
		opt.Format = reader.Format(flags.format)
	}
	sep := []rune(flags.separator)
	if len(sep) != 1 {
		return opt, fmt.Errorf("--separator must be a single character")
	}
	opt.Separator = sep[0]
	quote := []rune(flags.quote)
	if len(quote) != 1 {
		return opt, fmt.Errorf("--quote-char must be a single character")
	}
	opt.Quote = quote[0]
	opt.NoHeader = flags.noHeader
	opt.IgnoreErrors = flags.ignoreErrors
	switch reader.InferMode(flags.inferSchema) {
	case reader.InferNo, reader.InferFast, reader.InferSafe:
		opt.InferSchema = reader.InferMode(flags.inferSchema)
	default:
		return opt, fmt.Errorf("--infer-schema must be one of: no, fast, safe")
	}
	opt.InferTypes = flags.inferTypes
	opt.TruncateRagged = flags.truncateRagged
	opt.Widths = flags.widths
	opt.SeparatorLength = flags.separatorLength
	opt.FlexibleWidth = !flags.noFlexibleWidth
	opt.Key = flags.key
	return opt, nil
}
