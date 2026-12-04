// 本文件验证 console.language 与 update_check 配置的默认值和 YAML 加载结果
// 测试使用 example 通用占位值与 t.TempDir 临时文件，不依赖仓库中的本地配置
//
// This file verifies the default values and YAML loading results of console.language and update_check
// Tests use generic example fixtures and temporary files from t.TempDir, without relying on the local repository configuration
package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"openfield/internal/config"
)

func TestConsoleLanguageDefault(t *testing.T) {
	cfg := config.Default()
	if cfg.Console.Language != "en-US" {
		t.Errorf("Default().Console.Language = %q, want en-US", cfg.Console.Language)
	}
}

func TestConsoleLanguageFromYAML(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"configured en-US", "console:\n  language: \"en-US\"\n", "en-US"},
		{"unsupported value is stored as-is", "console:\n  language: \"bilingual\"\n", "bilingual"},
		{"missing section stays default", "server:\n  region: \"example\"\n", "en-US"},
		{"empty value", "console:\n  language: \"\"\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "example.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatalf("write example config: %v", err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.Console.Language != tc.want {
				t.Errorf("Console.Language = %q, want %q", cfg.Console.Language, tc.want)
			}
		})
	}
}

func TestUpdateCheckDefault(t *testing.T) {
	cfg := config.Default()
	if !cfg.UpdateCheck.Enabled {
		t.Errorf("Default().UpdateCheck.Enabled = false, want true")
	}
}

func TestUpdateCheckFromYAML(t *testing.T) {
	cases := []struct {
		name        string
		yaml        string
		wantEnabled bool
	}{
		{"explicit false", "update_check:\n  enabled: false\n", false},
		{"explicit true", "update_check:\n  enabled: true\n", true},
		{"missing section keeps default", "server:\n  region: \"example\"\n", true},
		{"unknown url keys are ignored", "update_check:\n  enabled: false\n  url: \"http://127.0.0.1/example\"\n  release_page_url: \"http://127.0.0.1/releases/latest\"\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "example.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatalf("write example config: %v", err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.UpdateCheck.Enabled != tc.wantEnabled {
				t.Errorf("UpdateCheck.Enabled = %t, want %t", cfg.UpdateCheck.Enabled, tc.wantEnabled)
			}
		})
	}
}
