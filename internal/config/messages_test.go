// 本文件验证配置错误文案的中英文键集一致，并覆盖中文非法半径提示
//
// This file verifies the Chinese and English configuration-message tables share identical keys and covers the Chinese invalid-radius message
package config

import (
	"strings"
	"testing"

	"openfield/internal/i18n"
)

func TestConfigMessagesBilingualKeys(t *testing.T) {
	if len(zhHansMessages) != len(enUSMessages) {
		t.Fatalf("message table sizes differ: zh=%d en=%d", len(zhHansMessages), len(enUSMessages))
	}
	for key := range zhHansMessages {
		if _, ok := enUSMessages[key]; !ok {
			t.Fatalf("English table is missing key %q", key)
		}
	}
}

func TestConfigValidationUsesConsoleLanguage(t *testing.T) {
	cfg := Default()
	cfg.Console.Language = string(i18n.LangZhHans)
	cfg.Gateway.SceneSyncCullRadiusM = 0
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "必须为正数") {
		t.Fatalf("Validate error = %v, want Chinese radius message", err)
	}
}
