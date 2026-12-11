// 本文件验证配置错误文案的简繁中文、日文与英文键集一致，并覆盖各支持语言的非法半径提示
//
// This file verifies the Simplified Chinese, Traditional Chinese, Japanese, and English configuration-message tables share identical keys and covers the invalid-radius message in every supported language
package config

import (
	"strings"
	"testing"

	"openfield/internal/i18n"
)

func TestConfigMessagesBilingualKeys(t *testing.T) {
	t.Parallel()
	if len(zhHansMessages) != len(enUSMessages) || len(zhHansMessages) != len(zhHantMessages) || len(zhHansMessages) != len(jaJPMessages) {
		t.Fatalf("message table sizes differ: zh=%d hant=%d ja=%d en=%d", len(zhHansMessages), len(zhHantMessages), len(jaJPMessages), len(enUSMessages))
	}
	for key := range zhHansMessages {
		if _, ok := enUSMessages[key]; !ok {
			t.Fatalf("English table is missing key %q", key)
		}
		if _, ok := zhHantMessages[key]; !ok {
			t.Fatalf("Traditional Chinese table is missing key %q", key)
		}
		if _, ok := jaJPMessages[key]; !ok {
			t.Fatalf("Japanese table is missing key %q", key)
		}
	}
}

func TestConfigValidationUsesConsoleLanguage(t *testing.T) {
	t.Parallel()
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

	cfg.Console.Language = string(i18n.LangJaJP)
	err = cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "正の値である必要があります") {
		t.Fatalf("Validate error = %v, want Japanese radius message", err)
	}
}
