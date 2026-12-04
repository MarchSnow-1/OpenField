// 本文件验证 console.language 配置的默认值与 YAML 加载结果
// 测试使用 example 通用占位值与 t.TempDir 临时文件，不依赖仓库中的本地配置
//
// This file verifies the default value and YAML loading result of console.language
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
