package cmd

import "testing"

func TestEnginesOracleDriverMissing(t *testing.T) {
	engines := discoverEngines()
	byID := make(map[string]EngineInfo, len(engines))
	for _, e := range engines {
		byID[e.ID] = e
	}
	oracle, ok := byID["oracle"]
	if !ok {
		t.Fatal("oracle engine missing from discoverEngines")
	}
	if oracle.Available || oracle.Reason != "driver_missing" {
		t.Fatalf("oracle = %+v, want Available=false Reason=driver_missing", oracle)
	}
	for _, id := range []string{"mysql", "postgres", "sqlserver", "sqlite"} {
		e, ok := byID[id]
		if !ok {
			t.Fatalf("%s engine missing from discoverEngines", id)
		}
		if !e.Available || e.Reason != "" {
			t.Fatalf("%s = %+v, want Available=true with empty reason", id, e)
		}
	}
	redis, ok := byID["redis"]
	if !ok {
		t.Fatal("redis engine missing from discoverEngines")
	}
	if redis.Available || redis.Reason != "plugin_missing" {
		t.Fatalf("redis = %+v, want Available=false Reason=plugin_missing", redis)
	}
}
