// 本文件验证 console.language、update_check 与 permission 配置的默认值和 YAML 加载结果
// 测试使用 example 通用占位值与 t.TempDir 临时文件，不依赖仓库中的本地配置
//
// This file verifies the default values and YAML loading results of console.language, update_check, and permission
// Tests use generic example fixtures and temporary files from t.TempDir, without relying on the local repository configuration
package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"openfield/internal/config"
)

// TestTablesPathDefault 验证 tables_path 默认值为空
//
// TestTablesPathDefault verifies tables_path defaults to an empty string
func TestTablesPathDefault(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	if cfg.Server.TablesPath != "" {
		t.Errorf("Default().Server.TablesPath = %q, want empty", cfg.Server.TablesPath)
	}
}

// TestTablesPathFromYAML 验证显式配置的 tables_path 能被读到
//
// TestTablesPathFromYAML verifies an explicitly configured tables_path is loaded
func TestTablesPathFromYAML(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "example.yaml")
	raw := "server:\n  tables_path: \"./data/example/tables.gz\"\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write example config: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	if got, want := cfg.Server.TablesPath, "./data/example/tables.gz"; got != want {
		t.Errorf("Server.TablesPath = %q, want %q", got, want)
	}
}

func TestConsoleLanguageDefault(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	if cfg.Console.Language != "en-US" {
		t.Errorf("Default().Console.Language = %q, want en-US", cfg.Console.Language)
	}
}

func TestConsoleLanguageFromYAML(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"configured en-US", "console:\n  language: \"en-US\"\n", "en-US"},
		{"configured zh-Hant", "console:\n  language: \"zh-Hant\"\n", "zh-Hant"},
		{"configured ja-JP", "console:\n  language: \"ja-JP\"\n", "ja-JP"},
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
	t.Parallel()
	cfg := config.Default()
	if !cfg.UpdateCheck.Enabled {
		t.Errorf("Default().UpdateCheck.Enabled = false, want true")
	}
}

func TestUpdateCheckFromYAML(t *testing.T) {
	t.Parallel()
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

// TestPermissionBootstrapAdmins 验证预置管理员默认留空且 YAML 中的 UID 按顺序加载
//
// TestPermissionBootstrapAdmins verifies bootstrap administrators default to empty and YAML uids load in order
func TestPermissionBootstrapAdmins(t *testing.T) {
	t.Parallel()
	if got := config.Default().Permission.BootstrapAdminUIDs; len(got) != 0 {
		t.Errorf("Default().Permission.BootstrapAdminUIDs = %v, want empty", got)
	}

	path := filepath.Join(t.TempDir(), "example.yaml")
	raw := "permission:\n  bootstrap_admin_uids: [100001, 100002]\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write example config: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	got := cfg.Permission.BootstrapAdminUIDs
	if len(got) != 2 || got[0] != 100001 || got[1] != 100002 {
		t.Errorf("Permission.BootstrapAdminUIDs = %v, want [100001 100002]", got)
	}
}
