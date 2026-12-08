// 本文件验证配置错误文案的简繁中文与英文键集一致，并覆盖简繁中文的非法半径提示
//
// This file verifies the Simplified Chinese, Traditional Chinese, and English configuration-message tables share identical keys and covers the invalid-radius message in both Chinese variants
package config

import (
	"strings"
	"testing"

	"openfield/internal/i18n"
)

func TestConfigMessagesBilingualKeys(t *testing.T) {
	if len(zhHansMessages) != len(enUSMessages) || len(zhHansMessages) != len(zhHantMessages) {
		t.Fatalf("message table sizes differ: zh=%d hant=%d en=%d", len(zhHansMessages), len(zhHantMessages), len(enUSMessages))
	}
	for key := range zhHansMessages {
		if _, ok := enUSMessages[key]; !ok {
			t.Fatalf("English table is missing key %q", key)
		}
		if _, ok := zhHantMessages[key]; !ok {
			t.Fatalf("Traditional Chinese table is missing key %q", key)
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

	cfg.Console.Language = string(i18n.LangZhHant)
	err = cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "必須為正數") {
		t.Fatalf("Validate error = %v, want Traditional Chinese radius message", err)
	}
}
