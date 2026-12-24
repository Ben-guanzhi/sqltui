// Package pluginbe is the host side of sqltui's process plugins (波 100
// 对齐 dbstudio): it implements db.Backend by translating each method into
// one newline-delimited JSON request over the child process's stdio.
//
// One process is one connection: it is spawned at Dial and dies at Close, so
// a plugin crash is contained to the tab that owns it and the pool never
// needs a connection id in the protocol. The plugin's stderr is dropped.

package pluginbe

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/db/pluginwire"
)

// ConnSpec is a connection's dial parameters — the same fields the form
// collects. A plugin decodes it from stdin's first line to open its own handle.
type ConnSpec struct {
	Kind     string `json:"kind"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Database string `json:"database"`
	SSLMode  string `json:"sslMode"`
	Org      string `json:"org,omitempty"`
}

// Backend is one live plugin connection.
type Backend struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader

	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[int64]chan pluginwire.Response
	nextID  atomic.Int64
	readErr error
	closed  atomic.Bool

	kind  string
	title string
}

// HostVersion is compared against the plugin's optional min_host_version.
// It can be overridden by the CLI build metadata.
var HostVersion = "1.0.0"

func validateBanner(ban pluginwire.Banner, exe, wantKind, hostVersion string) error {
	if ban.Proto != pluginwire.ProtocolName || ban.Version != pluginwire.ProtocolVersion {
		return fmt.Errorf("[PLUGIN_API_MISMATCH] plugin %q protocol %q v%d is not %q v%d (plugin api_version=%d, host api_version=%d); rebuild the plugin for this host",
			exe, ban.Proto, ban.Version, pluginwire.ProtocolName, pluginwire.ProtocolVersion, ban.APIVersion, pluginwire.PluginAPIVersion)
	}
	if ban.APIVersion != pluginwire.PluginAPIVersion {
		legacy := ""
		if ban.APIVersion == 0 {
			legacy = " (missing api_version: legacy plugin)"
		}
		return fmt.Errorf("[PLUGIN_API_MISMATCH] plugin %q api_version=%d%s is not supported by host api_version=%d (plugin name=%q, min_host_version=%q); rebuild/upgrade the plugin",
			exe, ban.APIVersion, legacy, pluginwire.PluginAPIVersion, ban.Name, ban.MinHostVersion)
	}
	if ban.MinHostVersion != "" && compareSemver(hostVersion, ban.MinHostVersion) < 0 {
		return fmt.Errorf("[PLUGIN_API_MISMATCH] plugin %q requires host >= %s, current host %s (plugin api_version=%d, host api_version=%d); upgrade sqltui",
			exe, ban.MinHostVersion, hostVersion, ban.APIVersion, pluginwire.PluginAPIVersion)
	}
	if ban.Kind != wantKind {
		return fmt.Errorf("plugin %q serves kind %q, not %q", exe, ban.Kind, wantKind)
	}
	return nil
}

// compareSemver compares dotted numeric versions; non-numeric prefixes sort as 0.
func compareSemver(a, b string) int {
	parse := func(s string) []int {
		parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".")
		out := make([]int, len(parts))
		for i, p := range parts {
			n := 0
			for _, r := range p {
				if r < '0' || r > '9' {
					break
				}
				n = n*10 + int(r-'0')
			}
			out[i] = n
		}
		return out
	}
	aa, bb := parse(a), parse(b)
	for i := 0; i < len(aa) || i < len(bb); i++ {
		av, bv := 0, 0
		if i < len(aa) {
			av = aa[i]
		}
		if i < len(bb) {
			bv = bb[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

// Dial starts a plugin executable and sends the connection spec over stdin
// (never argv/environment, so the password never appears in process listings).
func Dial(ctx context.Context, exe string, spec ConnSpec) (*Backend, error) {
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode connection spec: %w", err)
	}
	cmd := exec.Command(exe)
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start plugin: %w", err)
	}
	// First stdin line is the connection spec; no secret enters argv.
	if _, err := fmt.Fprintf(stdin, "%s\n", specJSON); err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("send connection spec: %w", err)
	}
	b := &Backend{
		cmd:     cmd,
		stdin:   stdin,
		stdout:  bufio.NewReader(stdout),
		pending: map[int64]chan pluginwire.Response{},
	}
	// Banner first. A timeout must not hang the TUI on a silent executable.
	type bannerResult struct {
		banner pluginwire.Banner
		err    error
	}
	ch := make(chan bannerResult, 1)
	go func() {
		line, err := b.stdout.ReadBytes('\n')
		if err != nil {
			ch <- bannerResult{err: err}
			return
		}
		var ban pluginwire.Banner
		if err := json.Unmarshal(line, &ban); err != nil {
			ch <- bannerResult{err: fmt.Errorf("decode banner: %w", err)}
			return
		}
		ch <- bannerResult{banner: ban}
	}()
	var ban pluginwire.Banner
	select {
	case r := <-ch:
		if r.err != nil {
			_ = b.kill()
			if detail := strings.TrimSpace(stderr.String()); detail != "" {
				return nil, fmt.Errorf("%s", flattenStderr(detail))
			}
			return nil, fmt.Errorf("plugin banner: %w", r.err)
		}
		ban = r.banner
	case <-time.After(15 * time.Second):
		_ = b.kill()
		return nil, fmt.Errorf("plugin banner timeout (no banner in 15s)%s", stderrDetail(stderr.String()))
	case <-ctx.Done():
		_ = b.kill()
		return nil, fmt.Errorf("%w%s", ctx.Err(), stderrDetail(stderr.String()))
	}
	if err := validateBanner(ban, exe, spec.Kind, HostVersion); err != nil {
		_ = b.kill()
		return nil, err
	}
	b.kind = ban.Kind
	// readLoop must be running before the first call: the title round trip
	// below is an ordinary request/response, not part of the banner.
	go b.readLoop()
	// The banner's Name is a display fallback; the connection's own Title
	// comes from the plugin's Title() method over the wire, cached at dial
	// so the TUI never pays a round trip for a status-bar string.
	if err := b.call(context.Background(), pluginwire.MethodTitle, nil, &b.title); err != nil {
		_ = b.kill()
		return nil, fmt.Errorf("plugin title: %w", err)
	}
	return b, nil
}

func (b *Backend) readLoop() {
	for {
		line, err := b.stdout.ReadBytes('\n')
		if len(line) > 0 {
			var res pluginwire.Response
			if json.Unmarshal(line, &res) == nil {
				b.mu.Lock()
				ch := b.pending[res.ID]
				delete(b.pending, res.ID)
				b.mu.Unlock()
				if ch != nil {
					ch <- res
				}
			}
		}
		if err != nil {
			b.mu.Lock()
			b.readErr = err
			for id, ch := range b.pending {
				ch <- pluginwire.Response{ID: id, Error: "plugin process exited: " + err.Error()}
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
	}
}

// call performs one request/response round trip.
func (b *Backend) call(ctx context.Context, method string, params, result any) error {
	if b.closed.Load() {
		return fmt.Errorf("plugin connection is closed")
	}
	var raw json.RawMessage
	if params != nil {
		var err error
		raw, err = json.Marshal(params)
		if err != nil {
			return fmt.Errorf("encode params: %w", err)
		}
	}
	id := b.nextID.Add(1)
	ch := make(chan pluginwire.Response, 1)
	b.mu.Lock()
	b.pending[id] = ch
	b.mu.Unlock()
	frame, err := json.Marshal(pluginwire.Request{ID: id, Method: method, Params: raw})
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	_, err = fmt.Fprintf(b.stdin, "%s\n", frame)
	b.writeMu.Unlock()
	if err != nil {
		return fmt.Errorf("write to plugin: %w", err)
	}
	select {
	case res := <-ch:
		if res.Error != "" {
			return fmt.Errorf("%s", res.Error)
		}
		if result != nil && len(res.Result) > 0 {
			return json.Unmarshal(res.Result, result)
		}
		return nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return ctx.Err()
	case <-time.After(60 * time.Second):
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return fmt.Errorf("plugin %s timed out", method)
	}
}

var _ db.Backend = (*Backend)(nil)

func (b *Backend) Kind() string  { return b.kind }
func (b *Backend) Title() string { return b.title }

func (b *Backend) Run(stmt string) (db.Result, error) {
	var wire pluginwire.Result
	if err := b.call(context.Background(), pluginwire.MethodRun, pluginwire.StmtArgs{Stmt: stmt}, &wire); err != nil {
		return db.Result{}, err
	}
	return pluginwire.DecodeResult(wire)
}

func (b *Backend) Namespaces() ([]string, error) {
	var out []string
	err := b.call(context.Background(), pluginwire.MethodNamespaces, nil, &out)
	return out, err
}

func (b *Backend) Tables(namespace string) ([]string, error) {
	var out []string
	err := b.call(context.Background(), pluginwire.MethodTables, pluginwire.NSArgs{Namespace: namespace}, &out)
	return out, err
}

func (b *Backend) FetchTable(namespace, table string, limit int) (*data.Frame, error) {
	var wire *pluginwire.Frame
	if err := b.call(context.Background(), pluginwire.MethodFetchTable,
		pluginwire.FetchArgs{Namespace: namespace, Table: table, Limit: limit}, &wire); err != nil {
		return nil, err
	}
	return pluginwire.DecodeFrame(wire)
}

func (b *Backend) PrimaryKeys(namespace, table string) ([]string, error) {
	var out []string
	err := b.call(context.Background(), pluginwire.MethodPrimaryKeys,
		pluginwire.TableArgs{Namespace: namespace, Table: table}, &out)
	return out, err
}

func (b *Backend) ColumnsMeta(namespace, table string) ([]db.ColumnMeta, error) {
	var out []db.ColumnMeta
	err := b.call(context.Background(), pluginwire.MethodColumnsMeta,
		pluginwire.TableArgs{Namespace: namespace, Table: table}, &out)
	return out, err
}

func (b *Backend) ColumnIndexTypes(namespace, table string) (map[string]string, error) {
	out := map[string]string{}
	err := b.call(context.Background(), pluginwire.MethodColumnIndexTypes,
		pluginwire.TableArgs{Namespace: namespace, Table: table}, &out)
	return out, err
}

func (b *Backend) Close() error {
	if !b.closed.CompareAndSwap(false, true) {
		return nil
	}
	// Best effort: tell the plugin to release its handle, then close the pipe
	// and reap the process so nothing is left behind.
	_, _ = fmt.Fprintf(b.stdin, "%s\n", mustJSON(pluginwire.Request{
		ID: b.nextID.Add(1), Method: pluginwire.MethodClose,
	}))
	_ = b.stdin.Close()
	return b.cmd.Wait()
}

func (b *Backend) kill() error {
	_ = b.stdin.Close()
	if b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
	}
	return b.cmd.Wait()
}

// flattenStderr turns the plugin's own startup error (for example a failed
// database connection) into a single-line message.
func flattenStderr(s string) string {
	if len(s) > 800 {
		s = s[:800] + "..."
	}
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " | ")
	return s
}

// stderrDetail surfaces the plugin's own startup error for timeout paths.
func stderrDetail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return " — plugin stderr: " + flattenStderr(s)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
