// 本文件验证 console.language 的写回行为
// 用例覆盖已有文件保留注释与其他字段、缺少 console 段、缺少 language 键、空白文件与目标文件不存在
// 测试统一使用 t.TempDir 与 example 通用占位值，不读写仓库内的本地配置
//
// This file verifies write-back behavior for console.language
// Cases cover preserving comments and other fields in an existing file, a missing console section, a missing language key, a blank file, and a missing target file
// Tests use t.TempDir and generic example fixtures, operating only on temporary files
package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/config"
)

func writeExampleConfig(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write example config: %v", err)
	}
}

func TestSaveConsoleLanguagePreservesExistingDocument(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "example.yaml")
	raw := `# example configuration
server:
  region: "example" # keep the region comment
console:
  # keep the language comment
  language: "en-US" # keep the inline comment
log:
  debug: false
`
	writeExampleConfig(t, path, raw)

	if err := config.SaveConsoleLanguage(path, "zh-Hans"); err != nil {
		t.Fatalf("SaveConsoleLanguage(%s): %v", path, err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	if cfg.Console.Language != "zh-Hans" {
		t.Errorf("Console.Language = %q, want zh-Hans", cfg.Console.Language)
	}

	if err := config.SaveConsoleLanguage(path, "zh-Hant"); err != nil {
		t.Fatalf("SaveConsoleLanguage(zh-Hant): %v", err)
	}
	if cfg, err = config.Load(path); err != nil {
		t.Fatalf("Load after zh-Hant save: %v", err)
	}
	if cfg.Console.Language != "zh-Hant" {
		t.Errorf("Console.Language = %q, want zh-Hant", cfg.Console.Language)
	}

	if err := config.SaveConsoleLanguage(path, "ja-JP"); err != nil {
		t.Fatalf("SaveConsoleLanguage(ja-JP): %v", err)
	}
	if cfg, err = config.Load(path); err != nil {
		t.Fatalf("Load after ja-JP save: %v", err)
	}
	if cfg.Console.Language != "ja-JP" {
		t.Errorf("Console.Language = %q, want ja-JP", cfg.Console.Language)
	}
	if cfg.Server.Region != "example" || cfg.Log.Debug {
		t.Errorf("existing fields changed: region=%q debug=%t", cfg.Server.Region, cfg.Log.Debug)
	}

	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	text := string(updated)
	for _, want := range []string{
		"# example configuration",
		"# keep the region comment",
		"# keep the language comment",
		"# keep the inline comment",
		`region: "example"`,
		"debug: false",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("updated config lost %q:\n%s", want, text)
		}
	}
	if !(strings.Index(text, "server:") < strings.Index(text, "console:") && strings.Index(text, "console:") < strings.Index(text, "log:")) {
		t.Errorf("top-level key order changed:\n%s", text)
	}
}

func TestSaveConsoleLanguageAddsMissingSectionAndKey(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
	}{
		{"missing console section", "server:\n  region: \"example\"\n"},
		{"missing language key", "server:\n  region: \"example\"\nconsole:\n  theme: \"example\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "example.yaml")
			writeExampleConfig(t, path, tc.raw)
			if err := config.SaveConsoleLanguage(path, "en-US"); err != nil {
				t.Fatalf("SaveConsoleLanguage(%s): %v", path, err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.Console.Language != "en-US" {
				t.Errorf("Console.Language = %q, want en-US", cfg.Console.Language)
			}
			if cfg.Server.Region != "example" {
				t.Errorf("Server.Region = %q, want example", cfg.Server.Region)
			}
		})
	}
}

func TestSaveConsoleLanguageHandlesMissingOrEmptyFile(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		prepare func(t *testing.T, path string)
	}{
		{"missing file", func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("create parent directory: %v", err)
			}
		}},
		{"empty file", func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("create parent directory: %v", err)
			}
			writeExampleConfig(t, path, "")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nested", "example.yaml")
			tc.prepare(t, path)
			if err := config.SaveConsoleLanguage(path, "zh-Hans"); err != nil {
				t.Fatalf("SaveConsoleLanguage(%s): %v", path, err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.Console.Language != "zh-Hans" {
				t.Errorf("Console.Language = %q, want zh-Hans", cfg.Console.Language)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read created config: %v", err)
			}
			if !strings.Contains(string(raw), "console:") || !strings.Contains(string(raw), `language: "zh-Hans"`) {
				t.Errorf("created config is not minimal console YAML:\n%s", raw)
			}
		})
	}
}
