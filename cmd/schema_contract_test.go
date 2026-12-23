package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func repoRootForSchema(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

func loadJSONFile(t *testing.T, path string) any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return v
}

func validateAgainstSchema(t *testing.T, schema map[string]any, value any, path string) {
	t.Helper()
	wantType, _ := schema["type"].(string)
	switch wantType {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("%s: want object, got %T", path, value)
		}
		if req, ok := schema["required"].([]any); ok {
			for _, r := range req {
				key, _ := r.(string)
				if _, exists := obj[key]; !exists {
					t.Fatalf("%s: missing required key %q", path, key)
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for k, v := range obj {
			if ps, ok := props[k].(map[string]any); ok {
				validateAgainstSchema(t, ps, v, path+"."+k)
			} else if ap, ok := schema["additionalProperties"].(map[string]any); ok {
				validateAgainstSchema(t, ap, v, path+"."+k)
			}
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			t.Fatalf("%s: want array, got %T", path, value)
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, item := range arr {
				validateAgainstSchema(t, items, item, path+"["+string(rune('0'+i))+"]")
			}
		}
	case "string":
		if _, ok := value.(string); !ok {
			t.Fatalf("%s: want string, got %T", path, value)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			t.Fatalf("%s: want boolean, got %T", path, value)
		}
	case "integer":
		if n, ok := value.(float64); !ok || n != float64(int64(n)) {
			t.Fatalf("%s: want integer, got %T", path, value)
		}
	case "number":
		if _, ok := value.(float64); !ok {
			t.Fatalf("%s: want number, got %T", path, value)
		}
	}
}

func TestJSONSchema(t *testing.T) {
	root := repoRootForSchema(t)
	names := []string{"query", "schema", "engines", "probe", "doctor", "dialects", "version", "error"}
	for _, name := range names {
		p := filepath.Join(root, "schema", "v1", name+".schema.json")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("missing schema %s: %v", name, err)
			continue
		}
		var s map[string]any
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Errorf("invalid schema JSON %s: %v", name, err)
			continue
		}
		if s["$schema"] == nil || s["type"] != "object" {
			t.Errorf("schema %s missing $schema/type", name)
		}
	}
}

func TestGoldenAgainstSchema(t *testing.T) {
	root := repoRootForSchema(t)
	pairs := map[string]string{
		"query_sample.json": "query", "schema_sample.json": "schema",
		"engines.json": "engines", "probe.json": "probe", "doctor.json": "doctor",
		"dialects.json": "dialects", "version.json": "version", "error_sample.json": "error",
	}
	for golden, schemaName := range pairs {
		gpath := filepath.Join(root, "testdata", "golden", golden)
		if _, err := os.Stat(gpath); err != nil {
			continue
		}
		var schema map[string]any
		raw, err := os.ReadFile(filepath.Join(root, "schema", "v1", schemaName+".schema.json"))
		if err != nil {
			t.Fatalf("schema %s: %v", schemaName, err)
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		validateAgainstSchema(t, schema, loadJSONFile(t, gpath), golden)
	}
}
