// 本文件验证资源回源开关的默认值、YAML 加载与回源地址的启动校验
// 测试使用 example 占位地址与 t.TempDir 临时文件，不访问真实 CDN
//
// This file verifies defaults, YAML loading, and startup validation for the resource fallback switch
// Tests use example placeholder addresses and temporary files under t.TempDir without contacting a real CDN
package config_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/config"
)

func TestResourceFallbackDefaults(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	if cfg.Dispatch.ResourceFallbackRedirect {
		t.Error("Default().Dispatch.ResourceFallbackRedirect = true, want false")
	}
	parsed, err := url.Parse(cfg.Dispatch.ResourceFallbackBaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		t.Fatalf("Default().Dispatch.ResourceFallbackBaseURL = %q, want absolute HTTP(S) URL", cfg.Dispatch.ResourceFallbackBaseURL)
	}
}

func TestResourceFallbackFromYAML(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "example.yaml")
	raw := "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"https://cdn.example.com/Resources/\"\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write example config: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	if !cfg.Dispatch.ResourceFallbackRedirect {
		t.Error("Dispatch.ResourceFallbackRedirect = false, want true from YAML")
	}
	if got, want := cfg.Dispatch.ResourceFallbackBaseURL, "https://cdn.example.com/Resources/"; got != want {
		t.Errorf("Dispatch.ResourceFallbackBaseURL = %q, want %q", got, want)
	}
}

func TestResourceFallbackValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		yaml      string
		wantErr   bool
		wantFlag  bool
		wantValue string
	}{
		{
			name:    "enabled with empty base",
			yaml:    "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"\"\n",
			wantErr: true,
		},
		{
			name:    "enabled with relative base",
			yaml:    "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"/Resources\"\n",
			wantErr: true,
		},
		{
			name:    "enabled with unsupported scheme",
			yaml:    "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"ftp://cdn.example.com/Resources\"\n",
			wantErr: true,
		},
		{
			name:    "enabled with query",
			yaml:    "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"https://cdn.example.com/Resources?mirror=example\"\n",
			wantErr: true,
		},
		{
			name:    "enabled with fragment",
			yaml:    "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"https://cdn.example.com/Resources#example\"\n",
			wantErr: true,
		},
		{
			name:      "disabled ignores invalid base",
			yaml:      "dispatch:\n  resource_fallback_redirect: false\n  resource_fallback_base_url: \"example\"\n",
			wantFlag:  false,
			wantValue: "example",
		},
		{
			name:      "enabled accepts trailing slash",
			yaml:      "dispatch:\n  resource_fallback_redirect: true\n  resource_fallback_base_url: \"https://cdn.example.com/Resources/\"\n",
			wantFlag:  true,
			wantValue: "https://cdn.example.com/Resources/",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "example.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatalf("write example config: %v", err)
			}
			cfg, err := config.Load(path)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "resource_fallback_base_url must be an absolute HTTP(S) URL") {
					t.Fatalf("Load error = %v, want invalid fallback URL message", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.Dispatch.ResourceFallbackRedirect != tc.wantFlag {
				t.Errorf("Dispatch.ResourceFallbackRedirect = %t, want %t", cfg.Dispatch.ResourceFallbackRedirect, tc.wantFlag)
			}
			if cfg.Dispatch.ResourceFallbackBaseURL != tc.wantValue {
				t.Errorf("Dispatch.ResourceFallbackBaseURL = %q, want %q", cfg.Dispatch.ResourceFallbackBaseURL, tc.wantValue)
			}
		})
	}
}
