package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const (
	ConfigVersion    = "2"
	MinConfigVersion = "1"
)

// ValidateConfigFile returns a non-nil error when an existing config file is
// not valid YAML. Missing files are valid (first run).
func ValidateConfigFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return err
	}
	return nil
}

// BackupConfig copies the current config to <path>.bak before a write.
func BackupConfig(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return writeFileAtomic(path+".bak", raw, 0600)
}

// MigrateConfig adds config_version while preserving unknown fields as a YAML
// node tree. It returns whether a change was made.
func MigrateConfig(raw []byte) ([]byte, bool, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, false, err
	}
	if len(root.Content) == 0 {
		return raw, false, nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil, false, fmt.Errorf("config root is not a mapping")
	}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value == "config_version" {
			if doc.Content[i+1].Value == ConfigVersion {
				return raw, false, nil
			}
			doc.Content[i+1].Value = ConfigVersion
			out, err := yaml.Marshal(&root)
			return out, err == nil, err
		}
	}
	doc.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Value: "config_version"}, {Kind: yaml.ScalarNode, Value: ConfigVersion}}, doc.Content...)
	out, err := yaml.Marshal(&root)
	return out, err == nil, err
}

// DowngradeSafe refuses to drop fields it does not understand; it returns the
// original bytes unchanged plus warnings when config_version is newer.
func DowngradeSafe(raw []byte) ([]byte, []string, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, nil, err
	}
	warnings := []string{}
	if len(root.Content) > 0 && root.Content[0].Kind == yaml.MappingNode {
		doc := root.Content[0]
		for i := 0; i+1 < len(doc.Content); i += 2 {
			if doc.Content[i].Value == "config_version" {
				v := doc.Content[i+1].Value
				if v != "" && v != ConfigVersion && v != MinConfigVersion {
					warnings = append(warnings, "unknown config_version "+v+"; keeping file unchanged")
				}
			}
		}
	}
	return append([]byte(nil), raw...), warnings, nil
}

// RepairConfig restores from .bak when present, otherwise writes a password-free template.
func RepairConfig(path string) (string, error) {
	if raw, err := os.ReadFile(path + ".bak"); err == nil {
		if err := writeFileAtomic(path, raw, 0600); err != nil {
			return "", err
		}
		return "restored from " + filepath.Base(path) + ".bak", nil
	}
	if err := WriteTemplate(path, true); err != nil {
		return "", err
	}
	return "generated password-free template", nil
}

// MigrateConfigFile backs up then migrates a config file in place.
func MigrateConfigFile(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	out, changed, err := MigrateConfig(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if err != nil || !changed {
		return false, err
	}
	if err := BackupConfig(path); err != nil {
		return false, err
	}
	if err := writeFileAtomic(path, out, 0600); err != nil {
		return false, err
	}
	return true, nil
}
