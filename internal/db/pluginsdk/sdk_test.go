package pluginsdk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/db/pluginbe"
	"github.com/LinPr/sqltui/internal/db/pluginwire"
)

// mockSource is a test Source that records calls and returns fixed results.
type mockSource struct {
	openCalls  []pluginbe.ConnSpec
	kind       string
	title      string
	runCalls   []string
	namespaces []string
	tables     []string
	fetchCalls []struct {
		ns, table string
		limit     int
	}
	pkCalls  []struct{ ns, table string }
	cmCalls  []struct{ ns, table string }
	citCalls []struct{ ns, table string }
	closed   bool
	openErr  error
	runErr   error
}

func (m *mockSource) Open(spec pluginbe.ConnSpec) error {
	m.openCalls = append(m.openCalls, spec)
	return m.openErr
}
func (m *mockSource) Kind() string  { return m.kind }
func (m *mockSource) Title() string { return m.title }
func (m *mockSource) Run(stmt string) (db.Result, error) {
	m.runCalls = append(m.runCalls, stmt)
	return db.Result{}, m.runErr
}
func (m *mockSource) Namespaces() ([]string, error) { return m.namespaces, nil }
func (m *mockSource) Tables(namespace string) ([]string, error) {
	m.tables = append(m.tables, namespace)
	return []string{"t1", "t2"}, nil
}
func (m *mockSource) FetchTable(namespace, table string, limit int) (*data.Frame, error) {
	m.fetchCalls = append(m.fetchCalls, struct {
		ns, table string
		limit     int
	}{namespace, table, limit})
	return &data.Frame{}, nil
}
func (m *mockSource) PrimaryKeys(namespace, table string) ([]string, error) {
	m.pkCalls = append(m.pkCalls, struct{ ns, table string }{namespace, table})
	return nil, nil
}
func (m *mockSource) ColumnsMeta(namespace, table string) ([]db.ColumnMeta, error) {
	m.cmCalls = append(m.cmCalls, struct{ ns, table string }{namespace, table})
	return nil, nil
}
func (m *mockSource) ColumnIndexTypes(namespace, table string) (map[string]string, error) {
	m.citCalls = append(m.citCalls, struct{ ns, table string }{namespace, table})
	return map[string]string{}, nil
}
func (m *mockSource) Close() error { m.closed = true; return nil }

func TestSpecFromInputValid(t *testing.T) {
	input := `{"kind":"mysql","host":"db","port":"3306","user":"u","password":"p","database":"db","sslMode":"disable","org":"o"}`
	r := bufio.NewReader(strings.NewReader(input + "\n"))
	spec, err := specFromInput(r)
	if err != nil {
		t.Fatalf("specFromInput: %v", err)
	}
	if spec.Kind != "mysql" || spec.Host != "db" || spec.Port != "3306" || spec.User != "u" || spec.Password != "p" || spec.Database != "db" || spec.SSLMode != "disable" || spec.Org != "o" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
}

func TestSpecFromInputInvalidJSON(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("not json\n"))
	if _, err := specFromInput(r); err == nil {
		t.Fatal("expected decode error")
	}
}

func TestSpecFromInputEOF(t *testing.T) {
	r := bufio.NewReader(strings.NewReader(""))
	if _, err := specFromInput(r); err == nil {
		t.Fatal("expected EOF error")
	}
}

func TestWriteLine(t *testing.T) {
	var buf bytes.Buffer
	if err := writeLine(&buf, map[string]string{"kind": "mysql"}); err != nil {
		t.Fatalf("writeLine: %v", err)
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatal("writeLine should end with newline")
	}
	var m map[string]string
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &m); err != nil {
		t.Fatalf("writeLine output not valid JSON: %v", err)
	}
	if m["kind"] != "mysql" {
		t.Fatalf("unexpected written content: %s", buf.String())
	}
}

func TestDispatchKindTitle(t *testing.T) {
	m := &mockSource{kind: "mysql", title: "MySQL on db"}
	for _, method := range []string{pluginwire.MethodKind, pluginwire.MethodTitle} {
		req := pluginwire.Request{ID: 1, Method: method}
		result, err := dispatch(m, req)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", method, err)
		}
		expected := m.kind
		if method == pluginwire.MethodTitle {
			expected = m.title
		}
		if result != expected {
			t.Errorf("%s: result = %v, want %v", method, result, expected)
		}
	}
}

func TestDispatchRun(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodRun, Params: []byte(`{"stmt":"SELECT 1"}`)}
	result, err := dispatch(m, req)
	if err != nil {
		t.Fatalf("dispatch Run: %v", err)
	}
	if len(m.runCalls) != 1 || m.runCalls[0] != "SELECT 1" {
		t.Fatalf("Run not called with expected stmt: %v", m.runCalls)
	}
	_ = result
}

func TestDispatchRunError(t *testing.T) {
	m := &mockSource{runErr: errors.New("run failed")}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodRun, Params: []byte(`{"stmt":"SELECT 1"}`)}
	if _, err := dispatch(m, req); err == nil || err.Error() != "run failed" {
		t.Fatalf("expected Run error to propagate: %v", err)
	}
}

func TestDispatchNamespaces(t *testing.T) {
	m := &mockSource{namespaces: []string{"db1", "db2"}}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodNamespaces}
	result, err := dispatch(m, req)
	if err != nil {
		t.Fatalf("dispatch Namespaces: %v", err)
	}
	got, ok := result.([]string)
	if !ok {
		t.Fatalf("expected []string, got %T", result)
	}
	if len(got) != 2 || got[0] != "db1" || got[1] != "db2" {
		t.Fatalf("unexpected namespaces: %v", got)
	}
}

func TestDispatchTables(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodTables, Params: []byte(`{"namespace":"ns1"}`)}
	result, err := dispatch(m, req)
	if err != nil {
		t.Fatalf("dispatch Tables: %v", err)
	}
	if len(m.tables) != 1 || m.tables[0] != "ns1" {
		t.Fatalf("Tables not called with expected namespace: %v", m.tables)
	}
	_ = result
	got, ok := result.([]string)
	if !ok {
		t.Fatalf("expected []string, got %T", result)
	}
	if len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Fatalf("unexpected tables: %v", got)
	}
}

func TestDispatchFetchTable(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodFetchTable, Params: []byte(`{"namespace":"ns1","table":"t1","limit":10}`)}
	result, err := dispatch(m, req)
	if err != nil {
		t.Fatalf("dispatch FetchTable: %v", err)
	}
	if len(m.fetchCalls) != 1 || m.fetchCalls[0].ns != "ns1" || m.fetchCalls[0].table != "t1" || m.fetchCalls[0].limit != 10 {
		t.Fatalf("FetchTable not called with expected args: %+v", m.fetchCalls)
	}
	_ = result
}

func TestDispatchPrimaryKeys(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodPrimaryKeys, Params: []byte(`{"namespace":"ns1","table":"t1"}`)}
	if _, err := dispatch(m, req); err != nil {
		t.Fatalf("dispatch PrimaryKeys: %v", err)
	}
	if len(m.pkCalls) != 1 || m.pkCalls[0].ns != "ns1" || m.pkCalls[0].table != "t1" {
		t.Fatalf("PrimaryKeys not called with expected args: %+v", m.pkCalls)
	}
}

func TestDispatchColumnsMeta(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodColumnsMeta, Params: []byte(`{"namespace":"ns1","table":"t1"}`)}
	if _, err := dispatch(m, req); err != nil {
		t.Fatalf("dispatch ColumnsMeta: %v", err)
	}
	if len(m.cmCalls) != 1 || m.cmCalls[0].ns != "ns1" || m.cmCalls[0].table != "t1" {
		t.Fatalf("ColumnsMeta not called with expected args: %+v", m.cmCalls)
	}
}

func TestDispatchColumnIndexTypes(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodColumnIndexTypes, Params: []byte(`{"namespace":"ns1","table":"t1"}`)}
	if _, err := dispatch(m, req); err != nil {
		t.Fatalf("dispatch ColumnIndexTypes: %v", err)
	}
	if len(m.citCalls) != 1 || m.citCalls[0].ns != "ns1" || m.citCalls[0].table != "t1" {
		t.Fatalf("ColumnIndexTypes not called with expected args: %+v", m.citCalls)
	}
}

func TestDispatchUnknownMethod(t *testing.T) {
	m := &mockSource{}
	req := pluginwire.Request{ID: 1, Method: "unknown.method"}
	if _, err := dispatch(m, req); err == nil {
		t.Fatal("expected error for unknown method")
	}
}

func TestServeBanner(t *testing.T) {
	m := &mockSource{kind: "mysql", title: "MySQL"}
	var w bytes.Buffer
	r := strings.NewReader("")
	ban := pluginwire.Banner{Kind: "mysql", Name: "test"}
	err := Serve(m, ban, r, &w)
	if err != nil && err != io.EOF {
		t.Fatalf("Serve on empty reader: %v", err)
	}
	output := w.String()
	if !strings.Contains(output, `"kind":"mysql"`) {
		t.Fatalf("banner not written: %s", output)
	}
	if !m.closed {
		t.Fatal("source should be closed after Serve")
	}
}

func TestServeCloseMethod(t *testing.T) {
	m := &mockSource{}
	var w bytes.Buffer
	req := pluginwire.Request{ID: 1, Method: pluginwire.MethodClose}
	line, _ := json.Marshal(req)
	r := strings.NewReader(string(line) + "\n")
	ban := pluginwire.Banner{Kind: "mysql", Name: "test"}
	err := Serve(m, ban, r, &w)
	if err != nil {
		t.Fatalf("Serve Close: %v", err)
	}
	if !m.closed {
		t.Fatal("source should be closed on Close method")
	}
	// Banner IS written (one line); Close itself writes no response line.
	lines := strings.Split(strings.TrimSpace(w.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 line (banner), got %d: %s", len(lines), w.String())
	}
	var banner pluginwire.Banner
	if err := json.Unmarshal([]byte(lines[0]), &banner); err != nil {
		t.Fatalf("first line is not a banner: %v", err)
	}
	if banner.Kind != "mysql" {
		t.Fatalf("banner kind = %q, want mysql", banner.Kind)
	}
}

func TestServeRequestResponse(t *testing.T) {
	m := &mockSource{kind: "mysql", title: "MySQL"}
	var w bytes.Buffer
	req := pluginwire.Request{ID: 42, Method: pluginwire.MethodKind}
	line, _ := json.Marshal(req)
	r := strings.NewReader(string(line) + "\n")
	ban := pluginwire.Banner{Kind: "mysql", Name: "test"}
	err := Serve(m, ban, r, &w)
	if err != nil && err != io.EOF {
		t.Fatalf("Serve: %v", err)
	}
	if !m.closed {
		t.Fatal("source should be closed after reader closes")
	}
	// Wait for the dispatch goroutine to flush the response.
	time.Sleep(50 * time.Millisecond)
	output := w.String()
	if !strings.Contains(output, `"id":42`) {
		t.Fatalf("response should carry request id: %s", output)
	}
	if !strings.Contains(output, `"result"`) {
		t.Fatalf("response should carry result: %s", output)
	}
}

// Ensure compile-time interface satisfaction.
var _ db.Backend = (*mockSource)(nil)
