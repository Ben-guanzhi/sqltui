package config

import (
	"fmt"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestConcurrentConfigWritesNoCorruption(t *testing.T) {
	useTempConfig(t)
	if err := WriteTemplate(ConfigFile, true); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_ = updateSection(func(c *SqlConfig) {
				if c.Mysql == nil {
					c.Mysql = &MysqlConfig{}
				}
				c.Mysql.UserName = fmt.Sprintf("u%d", n)
			})
		}(i)
	}
	wg.Wait()
	cfg, err := readConfig()
	if err != nil {
		t.Fatalf("config corrupted after concurrent writes: %v", err)
	}
	if cfg.Mysql == nil {
		t.Fatal("mysql section lost")
	}
	raw, err := ReadUIConfig()
	if err != nil {
		t.Fatal(err)
	}
	_ = raw
	_ = yaml.Marshal
}
