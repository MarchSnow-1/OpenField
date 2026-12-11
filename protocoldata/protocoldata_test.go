// 本文件验证协议数据容器的读写、损坏拒绝、必需段与容器表格内容
// 重新生成的外部 OFPD 容器由读取端按同一套规则解析
//
// This file verifies the protocol data container's round trips, corruption rejection, required sections, and container table content
// Any regenerated OFPD container is parsed by the reader under the same rules

package protocoldata_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openfield/internal/gamedata"
	"openfield/protocoldata"
)

// TestLoadFromRoundTrip 验证合法容器能从临时文件读回并与写入内容一致
//
// TestLoadFromRoundTrip verifies a valid container reads back from a temporary file with the written content
func TestLoadFromRoundTrip(t *testing.T) {
	t.Parallel()
	tables, err := json.Marshal(map[string][]map[string]any{
		"Example.Info": {{"ID": json.Number("7")}},
	})
	if err != nil {
		t.Fatalf("marshal example rows: %v", err)
	}
	encoded, err := protocoldata.Encode("example-version", []protocoldata.Section{
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: tables},
	})
	if err != nil {
		t.Fatalf("encode example container: %v", err)
	}
	path := filepath.Join(t.TempDir(), "example.gz")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write example container: %v", err)
	}

	data, err := protocoldata.LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom(%s): %v", path, err)
	}
	if got := data.SourceVersion(); got != "example-version" {
		t.Fatalf("source version = %q, want %q", got, "example-version")
	}
	rows, ok := data.TableRows("Example.Info")
	if !ok || len(rows) != 1 {
		t.Fatalf("Example.Info rows: want 1 row, got ok=%v len=%d", ok, len(rows))
	}
}

// TestLoadFromMissingPath 验证路径不存在时返回错误并包含该路径
//
// TestLoadFromMissingPath verifies a missing path returns an error naming that path
func TestLoadFromMissingPath(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "example-missing.gz")
	_, err := protocoldata.LoadFrom(path)
	if err == nil {
		t.Fatalf("LoadFrom(%s): expected an error, got nil", path)
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q does not contain path %q", err, path)
	}
}

// TestLoadFromInvalidContainer 验证内容不是合法容器时错误说明解码失败
//
// TestLoadFromInvalidContainer verifies invalid container content reports a decode failure
func TestLoadFromInvalidContainer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "example-invalid.gz")
	if err := os.WriteFile(path, []byte("not-an-ofpd-container"), 0o600); err != nil {
		t.Fatalf("write invalid example container: %v", err)
	}
	_, err := protocoldata.LoadFrom(path)
	if err == nil {
		t.Fatalf("LoadFrom(%s): expected an error, got nil", path)
	}
	if !strings.Contains(err.Error(), "decode") || !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q does not name the decode step and path %q", err, path)
	}
}

// TestLoadFromEmptyPath 验证空路径返回错误且不回退内嵌数据
//
// TestLoadFromEmptyPath verifies an empty path returns an error without falling back to embedded data
func TestLoadFromEmptyPath(t *testing.T) {
	t.Parallel()
	if _, err := protocoldata.LoadFrom(""); err == nil {
		t.Fatalf("LoadFrom(\"\"): expected an error, got nil")
	}
}

// TestContainerRoundTrip 验证容器读写、未知段跳过与未知行字段保留
//
// TestContainerRoundTrip verifies container round trips, unknown section skipping, and unknown row field preservation
func TestContainerRoundTrip(t *testing.T) {
	t.Parallel()
	row := map[string]any{
		"ID":    json.Number("7"),
		"Text":  json.Number("42"),
		"Extra": "unknown-field",
	}
	tables := map[string][]map[string]any{"Example.Info": {row}}
	tablesPayload, err := json.Marshal(tables)
	if err != nil {
		t.Fatalf("marshal tables rows: %v", err)
	}
	textsPayload, err := json.Marshal(map[string][]map[string]any{"StringExample": {{"ID": json.Number("1")}}})
	if err != nil {
		t.Fatalf("marshal texts rows: %v", err)
	}
	encoded, err := protocoldata.Encode("2026-01-02-03-04-05", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: []byte{0x01, 0x02}},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: tablesPayload},
		{Name: protocoldata.SectionTexts, Type: protocoldata.SectionJSONRows, Payload: textsPayload},
		{Name: "future_section", Type: protocoldata.SectionRaw, Payload: []byte{0xff}},
		{Name: "future_rows", Type: protocoldata.SectionJSONRows, Payload: []byte(`{"Example":[]}`)},
		{Name: "future_unknown_type", Type: 99, Payload: []byte{0x00}},
	})
	if err != nil {
		t.Fatalf("encode container: %v", err)
	}

	data, err := protocoldata.Decode(encoded)
	if err != nil {
		t.Fatalf("decode container: %v", err)
	}
	if got := data.SourceVersion(); got != "2026-01-02-03-04-05" {
		t.Fatalf("source version: want %q, got %q", "2026-01-02-03-04-05", got)
	}
	if got := string(data.CfgDescriptors()); got != "\x01\x02" {
		t.Fatalf("cfg descriptors: want %q, got %q", "\x01\x02", got)
	}
	rows, ok := data.TableRows("Example.Info")
	if !ok || len(rows) != 1 {
		t.Fatalf("Example.Info rows: want 1 row, got ok=%v len=%d", ok, len(rows))
	}
	if got, ok := rows[0]["Extra"].(string); !ok || got != "unknown-field" {
		t.Fatalf("unknown row field must be preserved, got %v", rows[0]["Extra"])
	}
	if _, ok := data.TableRows("Missing.Info"); ok {
		t.Fatalf("missing table must report ok=false")
	}
	if got := data.Texts()["StringExample"]; len(got) != 1 {
		t.Fatalf("texts StringExample rows: want 1, got %d", len(got))
	}
	if got := len(data.Sections()); got != 6 {
		t.Fatalf("section count: want 6, got %d", got)
	}

	// 未改动的原始段在重复编码时逐字节一致，便于在版本库中比较两次生成
	//
	// Encoding the same sections again stays byte identical so two generated containers are comparable in version control
	again, err := protocoldata.Encode("2026-01-02-03-04-05", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: []byte{0x01, 0x02}},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: tablesPayload},
		{Name: protocoldata.SectionTexts, Type: protocoldata.SectionJSONRows, Payload: textsPayload},
		{Name: "future_section", Type: protocoldata.SectionRaw, Payload: []byte{0xff}},
		{Name: "future_rows", Type: protocoldata.SectionJSONRows, Payload: []byte(`{"Example":[]}`)},
		{Name: "future_unknown_type", Type: 99, Payload: []byte{0x00}},
	})
	if err != nil {
		t.Fatalf("encode container again: %v", err)
	}
	if string(again) != string(encoded) {
		t.Fatalf("encoding the same sections twice must produce identical bytes")
	}
}

// TestDecodeRejectsCorruption 验证魔数错误、版本不支持与载荷截断都会被拒绝
//
// TestDecodeRejectsCorruption verifies that a wrong magic, an unsupported version, and a truncated payload are rejected
func TestDecodeRejectsCorruption(t *testing.T) {
	t.Parallel()
	valid, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: []byte{0x01}},
		{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: []byte(`{}`)},
	})
	if err != nil {
		t.Fatalf("encode container: %v", err)
	}
	cases := []struct {
		name    string
		payload []byte
	}{
		{"empty", nil},
		{"bad magic", append([]byte("XXXX"), valid[4:]...)},
		{"truncated", valid[:len(valid)-3]},
	}
	for _, testCase := range cases {
		if _, err := protocoldata.Decode(testCase.payload); err == nil {
			t.Fatalf("%s: expected an error, got nil", testCase.name)
		}
	}

	// 主版本不同或版本串不是语义化版本时都必须拒绝，替换时保持版本字段长度一致
	//
	// A different major or a string that is not a semantic version must both be rejected, and the replacement keeps the field length
	for _, unsupported := range []string{"2.0.0", "1.3.x"} {
		badVersion := append([]byte(nil), valid...)
		copy(badVersion[5:10], unsupported)
		if _, err := protocoldata.Decode(badVersion); err == nil {
			t.Fatalf("container version %q: expected an error, got nil", unsupported)
		}
	}

	// 缺少 tables 段的容器无法提供任何配置表，读取端据此处拒绝
	//
	// A container without the tables section cannot provide config tables, so the reader rejects it
	noTables, err := protocoldata.Encode("example", []protocoldata.Section{
		{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: []byte{0x01}},
	})
	if err != nil {
		t.Fatalf("encode container without tables: %v", err)
	}
	if _, err := protocoldata.Decode(noTables); err == nil {
		t.Fatalf("missing tables section: expected an error, got nil")
	}
}

// TestBundledDataContainsRequiredSections 验证外部 OFPD 容器带有全部必需段与两张文本子表
//
// TestBundledDataContainsRequiredSections verifies an external OFPD container carries every required section and both text sub-tables
func TestBundledDataContainsRequiredSections(t *testing.T) {
	t.Parallel()
	data, err := protocoldata.LoadFromEnv()
	if err != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", err)
	}
	if len(data.NetDescriptors()) == 0 {
		t.Fatalf("container has no net_descriptors section")
	}
	if len(data.CfgDescriptors()) == 0 {
		t.Fatalf("container has no cfg_descriptors section")
	}
	if data.SourceVersion() == "" {
		t.Fatalf("bundled data records an empty source version")
	}
	rows, ok := data.TableRows("Item.Item")
	if !ok || len(rows) == 0 {
		t.Fatalf("container has no Item.Item rows, ok=%v", ok)
	}
	texts := data.Texts()
	for _, sheet := range []string{"StringItemText", "StringScene"} {
		if len(texts[sheet]) == 0 {
			t.Fatalf("container text section has no %s rows", sheet)
		}
	}
	if len(data.SceneRows()) == 0 {
		t.Fatalf("container has no scene rows")
	}
	if len(data.MiniGameRows()) == 0 {
		t.Fatalf("container has no mini game rows")
	}
}

// TestLoadProtocolDataBuildsIndexes 验证外部协议数据能构造成完整的运行期索引
//
// TestLoadProtocolDataBuildsIndexes verifies an external protocol data container builds a complete set of runtime indexes
func TestLoadProtocolDataBuildsIndexes(t *testing.T) {
	t.Parallel()
	data, err := protocoldata.LoadFromEnv()
	if err != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		t.Fatalf("LoadProtocolData failed: %v", err)
	}
	if _, ok := tables.Items[10]; !ok {
		t.Fatalf("expected item 10 from the external container")
	}
	if len(tables.Scenes) == 0 || len(tables.Quests) == 0 || len(tables.Achieves) == 0 {
		t.Fatalf("expected non-empty scenes, quests, and achieves from the external container")
	}
	if _, ok := tables.SceneSpawnPoint(9999); !ok {
		t.Fatalf("expected main city spawn point from the container scene rows")
	}
}

// TestCheckSupportedAppliesSemverRules 验证同主版本内的兼容规则与主版本不同的拒绝行为
//
// TestCheckSupportedAppliesSemverRules verifies the compatibility rules within one major and the rejection of another major
func TestCheckSupported(t *testing.T) {
	t.Parallel()
	cases := []struct {
		version string
		ok      bool
	}{
		// 次版本更高或相同且修订版本更高都接受，次版本更低拒绝，主版本不同拒绝
		//
		// A higher minor, or the same minor with a higher or equal patch, is accepted, while a lower minor or another major is rejected
		{protocoldata.ContainerFormat, true},
		{"1.3.1", true},
		{"1.4.0", true},
		{"1.2.9", false},
		{"1.2.0", false},
		{"2.0.0", false},
		{"1.3", false},
	}
	for _, testCase := range cases {
		err := protocoldata.CheckSupported(testCase.version)
		if testCase.ok && err != nil {
			t.Fatalf("version %s should be supported, got %v", testCase.version, err)
		}
		if !testCase.ok && err == nil {
			t.Fatalf("version %s should be rejected", testCase.version)
		}
	}
}
