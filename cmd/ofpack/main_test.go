// 本文件验证 ofpack 的行集目录收集与容器往返，确保打包器只依赖通用输入
//
// This file verifies ofpack row-directory collection and container round-trip, so the packer depends on generic input only
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openfield/protocoldata"
)

// TestCollectRowsDirReadsEveryFile 验证目录内每个 JSON 文件都成为同名行集
//
// TestCollectRowsDirReadsEveryFile verifies every JSON file in the directory becomes a row set named after it
func TestCollectRowsDirReadsEveryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ExampleA.json"), []byte(`[{"ID":1},{"ID":2}]`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ExampleB.json"), []byte(`[]`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(`ignored`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	payload, err := collectRowsDir(dir)
	if err != nil {
		t.Fatalf("collect rows: %v", err)
	}
	var rows map[string][]map[string]any
	if err := json.Unmarshal(payload, &rows); err != nil {
		t.Fatalf("decode rows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 row sets, got %d", len(rows))
	}
	if len(rows["ExampleA"]) != 2 || len(rows["ExampleB"]) != 0 {
		t.Fatalf("unexpected row counts: %v", rows)
	}
}

// TestCollectRowsDirRejectsNonArray 验证文件内容不是行数组时直接报错而不是静默跳过
//
// TestCollectRowsDirRejectsNonArray verifies a file that is not a row array fails instead of being silently skipped
func TestCollectRowsDirRejectsNonArray(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Example.json"), []byte(`{"ID":1}`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if _, err := collectRowsDir(dir); err == nil {
		t.Fatal("expected an error for a non-array payload")
	}
}

// TestContainerRoundTrip 验证合成段打包成容器后能被读取端解析，且版本与生产者信息落盘
//
// TestContainerRoundTrip verifies synthetic sections packed into a container parse back, with version and producer recorded
func TestContainerRoundTrip(t *testing.T) {
	t.Parallel()
	container, err := protocoldata.EncodeWithProducer("example", "example-producer", []protocoldata.Section{
		{Name: protocoldata.SectionNetDescriptors, Type: protocoldata.SectionRaw, Payload: []byte{0x01, 0x02}},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: []byte(`{"Example":[{"ID":1}]}`)},
	})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	data, err := protocoldata.Decode(container)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if data.FormatVersion() != protocoldata.ContainerFormat {
		t.Fatalf("expected format %s, got %s", protocoldata.ContainerFormat, data.FormatVersion())
	}
	if data.ProducerVersion() != "example-producer" {
		t.Fatalf("unexpected producer version %q", data.ProducerVersion())
	}
	if rows, ok := data.TableRows("Example"); !ok || len(rows) != 1 {
		t.Fatalf("expected one Example row, got %v", rows)
	}
}
