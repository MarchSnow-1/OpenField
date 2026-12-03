// 本文件从客户端提取元数据中读取资源版本，供内置数据与本地客户端版本对比
//
// This file reads the resource version from client extraction metadata so the bundled data version can be compared with a local client

package protocoldata

import (
	"os"
	"path/filepath"
	"strings"
)

// ClientDataVersion 从 clientDir/extract_meta.txt 读取 version 字段
// 文件不存在或没有版本行时返回空字符串，调用方据此跳过版本比较而不是猜测版本
//
// ClientDataVersion reads the version field from clientDir/extract_meta.txt
// It returns an empty string when the file or the version line is absent, so callers skip the comparison instead of guessing
func ClientDataVersion(clientDir string) string {
	if clientDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(clientDir, "extract_meta.txt"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if version, ok := strings.CutPrefix(line, "version="); ok {
			return strings.TrimSpace(version)
		}
	}
	return ""
}
