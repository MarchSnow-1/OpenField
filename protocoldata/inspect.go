// 本文件把协议数据容器导出成可读 JSON，供调试与审阅工具展示容器内容
// 原始字节段只输出摘要与体积，JSON 行集段输出完整行数据以便审阅两次生成的差异
//
// This file exports a protocol data container as readable JSON for debugging and review tools
// Raw sections expose only a digest and sizes, while JSON row sections expose every row so two runs can be compared for differences

package protocoldata

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// inspectSection 描述 -inspect 输出中的一个段
//
// inspectSection describes one section in the -inspect output
type inspectSection struct {
	Name              string                      `json:"name"`
	Type              string                      `json:"type"`
	UncompressedBytes uint64                      `json:"uncompressedBytes"`
	CompressedBytes   uint64                      `json:"compressedBytes"`
	Entries           int                         `json:"entries,omitempty"`
	RowCount          int                         `json:"rowCount,omitempty"`
	SHA256            string                      `json:"sha256,omitempty"`
	Rows              map[string][]map[string]any `json:"rows,omitempty"`
}

// inspectDoc 描述 -inspect 输出文档，键名使用稳定的英文小驼峰便于反复比较
//
// inspectDoc describes the -inspect output document with stable lower camel case keys for repeated comparisons
type inspectDoc struct {
	Format           string           `json:"format"`
	ContainerVersion string           `json:"containerVersion"`
	SourceVersion    string           `json:"sourceVersion"`
	ProducerVersion  string           `json:"producerVersion"`
	Sections         []inspectSection `json:"sections"`
}

// Inspect 把协议数据容器导出成可读 JSON 并写到 out
// 原始字节段只输出摘要与体积，JSON 行集段输出完整行数据以便审阅两次生成的差异
//
// Inspect exports a protocol data container as readable JSON to out
// Raw sections expose only a digest and sizes, while JSON row sections expose every row so two runs can be compared for differences
func Inspect(path string, out io.Writer) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data, err := Decode(raw)
	if err != nil {
		return err
	}
	doc := inspectDoc{
		Format:           magic,
		ContainerVersion: data.FormatVersion(),
		SourceVersion:    data.SourceVersion(),
		ProducerVersion:  data.ProducerVersion(),
		Sections:         make([]inspectSection, 0, len(data.Sections())),
	}
	for _, section := range data.Sections() {
		item := inspectSection{
			Name:              section.Name,
			Type:              sectionTypeName(section.Type),
			UncompressedBytes: section.RawLen,
			CompressedBytes:   section.CompLen,
		}
		switch section.Type {
		case SectionRaw:
			sum := sha256.Sum256(section.Raw)
			item.SHA256 = hex.EncodeToString(sum[:])
		case SectionJSONRows:
			item.Rows = section.Rows
			item.Entries = len(section.Rows)
			for _, rows := range section.Rows {
				item.RowCount += len(rows)
			}
		}
		doc.Sections = append(doc.Sections, item)
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// sectionTypeName 把段类型常量转换成 -inspect 输出中的可读名字
//
// sectionTypeName turns a section type constant into the readable name used by the -inspect output
func sectionTypeName(sectionType uint8) string {
	switch sectionType {
	case SectionRaw:
		return "raw_bytes"
	case SectionJSONRows:
		return "json_rows"
	default:
		return fmt.Sprintf("unknown_%d", sectionType)
	}
}
