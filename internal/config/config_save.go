// 本文件提供把控制台语言写回 YAML 配置文件的持久化能力
// 写回基于 yaml.Node 语法树，只更新 console.language 叶子节点，保留原有注释、字段顺序与其他配置项
// 文件不存在或为空时创建最小配置，目录不存在时一并创建
// 落盘使用同目录临时文件加 os.Rename，写入或重命名失败时删除临时文件并返回错误
//
// This file provides persistence for writing the console language back to the YAML configuration file
// The update works on the yaml.Node syntax tree and only changes the console.language leaf, preserving existing comments, field order, and other settings
// A missing or empty file produces a minimal configuration, and missing parent directories are created as well
// Writing uses a temporary file in the same directory plus os.Rename, and a write or rename failure removes the temporary file and returns an error
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SaveConsoleLanguage 把语言写入 path 指向的 YAML 配置文件的 console.language 节点
// path 为空、文件无法解析或 console 节点类型不匹配时返回错误，不会覆盖原文件
// 文件不存在或内容为空时创建最小 console 配置，缺少 console 段或 language 键时自动补齐
//
// SaveConsoleLanguage writes language into the console.language node of the YAML file at path
// An empty path, an unparsable file, or an incompatible console node returns an error without overwriting the original file
// A missing or empty file creates a minimal console configuration, and a missing console section or language key is filled in
func SaveConsoleLanguage(path, language string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("config path is empty")
	}
	if strings.TrimSpace(language) == "" {
		return errors.New("console language is empty")
	}
	doc, err := loadConfigDocument(path)
	if err != nil {
		return err
	}
	root, err := documentRoot(doc)
	if err != nil {
		return err
	}
	console, err := ensureMapping(root, "console")
	if err != nil {
		return err
	}
	if err := setMappingValue(console, "language", language); err != nil {
		return err
	}
	raw, err := encodeConfigDocument(doc)
	if err != nil {
		return err
	}
	if err := writeFileAtomically(path, raw); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

// loadConfigDocument 读取并解析目标文件，缺失或空白内容返回一个空文档
//
// loadConfigDocument reads and parses the target file, returning an empty document for missing or blank content
func loadConfigDocument(path string) (*yaml.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return newConfigDocument(), nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return newConfigDocument(), nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse yaml %s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode {
		return nil, fmt.Errorf("parse yaml %s: unexpected root node kind %d", path, doc.Kind)
	}
	return &doc, nil
}

// newConfigDocument 构造仅含根映射的空 YAML 文档
//
// newConfigDocument builds an empty YAML document that holds one root mapping
func newConfigDocument() *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
}

// documentRoot 返回文档的根节点，根节点缺失时补一个映射
//
// documentRoot returns the document root and adds a mapping when the root is missing
func documentRoot(doc *yaml.Node) (*yaml.Node, error) {
	if len(doc.Content) == 0 {
		root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = []*yaml.Node{root}
		return root, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("yaml root is not a mapping")
	}
	return root, nil
}

// ensureMapping 返回 parent 中 key 对应的映射节点，缺少键时追加一个空映射
// 已有节点为 null 时替换成空映射，其他类型返回错误以避免破坏用户配置
//
// ensureMapping returns the mapping node stored under key in parent, appending an empty mapping when the key is missing
// A null node is replaced with an empty mapping, while any other type returns an error to avoid damaging user configuration
func ensureMapping(parent *yaml.Node, key string) (*yaml.Node, error) {
	if value := mappingValue(parent, key); value != nil {
		if isNullNode(value) {
			*value = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			return value, nil
		}
		if value.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s is not a mapping", key)
		}
		return value, nil
	}
	child := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	parent.Content = append(parent.Content, scalarNode(key), child)
	return child, nil
}

// setMappingValue 把 parent 中 key 对应的标量值改为 value，缺少键时追加键值对
// 已有节点不是标量时返回错误，键名与值的注释保持不变
//
// setMappingValue changes the scalar stored under key in parent to value, appending the pair when the key is missing
// A non-scalar node returns an error, and comments on the existing key and value are kept
func setMappingValue(parent *yaml.Node, key, value string) error {
	if current := mappingValue(parent, key); current != nil {
		if current.Kind != yaml.ScalarNode {
			return fmt.Errorf("%s is not a scalar", key)
		}
		current.Tag = "!!str"
		current.Value = value
		current.Style = yaml.DoubleQuotedStyle
		return nil
	}
	parent.Content = append(parent.Content, scalarNode(key), &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: value,
		Style: yaml.DoubleQuotedStyle,
	})
	return nil
}

// mappingValue 按顺序查找映射中的键，找不到时返回 nil
//
// mappingValue looks up a key in a mapping in order and returns nil when the key is absent
func mappingValue(parent *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			return parent.Content[i+1]
		}
	}
	return nil
}

// scalarNode 构造一个普通字符串键节点
//
// scalarNode builds a plain string key node
func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// isNullNode 判断节点是否表示 YAML null
//
// isNullNode reports whether a node represents YAML null
func isNullNode(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && (node.Tag == "!!null" || node.Value == "null" || node.Value == "~")
}

// encodeConfigDocument 以两空格缩进序列化文档，保持语法树中的注释
//
// encodeConfigDocument serializes the document with two-space indentation while keeping comments from the syntax tree
func encodeConfigDocument(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(doc); err != nil {
		_ = encoder.Close()
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	return buf.Bytes(), nil
}

// writeFileAtomically 把 data 写到 path 同目录的临时文件，同步后重命名覆盖目标
// 目标文件存在时沿用其权限位，临时文件在失败路径上由 defer 删除
//
// writeFileAtomically writes data to a temporary file next to path and renames it over the target after syncing
// An existing target keeps its permission bits, and a deferred cleanup removes the temporary file on failure paths
func writeFileAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
