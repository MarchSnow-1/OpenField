// 本文件验证场景同步节拍、距离裁剪默认值与裁剪配置的启动校验
// 测试使用 example 通用占位与 t.TempDir 临时 YAML，不依赖仓库中的本地配置
//
// This file verifies scene-sync tick rate and distance-culling defaults plus startup validation for culling configuration
// Tests use generic example fixtures and temporary YAML under t.TempDir, without relying on the local repository configuration
package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/config"
)

func TestSceneSyncGatewayDefaults(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	if cfg.Gateway.SceneSyncTPS != 5 {
		t.Errorf("Default().Gateway.SceneSyncTPS = %d, want 5", cfg.Gateway.SceneSyncTPS)
	}
	if !cfg.Gateway.SceneSyncCullEnabled {
		t.Error("Default().Gateway.SceneSyncCullEnabled = false, want true")
	}
	if cfg.Gateway.SceneSyncCullRadiusM != 80 {
		t.Errorf("Default().Gateway.SceneSyncCullRadiusM = %d, want 80", cfg.Gateway.SceneSyncCullRadiusM)
	}
	if cfg.Gateway.SceneSyncCullMaxPeers != 30 {
		t.Errorf("Default().Gateway.SceneSyncCullMaxPeers = %d, want 30", cfg.Gateway.SceneSyncCullMaxPeers)
	}
}

func TestSceneSyncCullConfigValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "zero radius",
			yaml:    "gateway:\n  scene_sync_cull_radius_m: 0\n",
			wantErr: "scene_sync_cull_radius_m must be positive",
		},
		{
			name:    "negative radius",
			yaml:    "gateway:\n  scene_sync_cull_radius_m: -10\n",
			wantErr: "scene_sync_cull_radius_m must be positive",
		},
		{
			name:    "zero max peers",
			yaml:    "gateway:\n  scene_sync_cull_max_peers: 0\n",
			wantErr: "scene_sync_cull_max_peers must be positive",
		},
		{
			name:    "max peers above limit",
			yaml:    "gateway:\n  scene_sync_cull_max_peers: 129\n",
			wantErr: "scene_sync_cull_max_peers must be at most 128",
		},
		{
			name: "culling disabled stays valid",
			yaml: "gateway:\n  scene_sync_cull_enabled: false\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "example.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatalf("write example config: %v", err)
			}
			cfg, err := config.Load(path)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%s): %v", path, err)
			}
			if cfg.Gateway.SceneSyncCullEnabled {
				t.Error("SceneSyncCullEnabled = true, want explicit false from YAML")
			}
		})
	}
}
