// 本文件验证协议数据容器的读写、损坏拒绝、必需段与内置表格内容
// 重新生成的 tables.gz 可直接替换仓库中的文件，读取端按同一套规则解析
//
// This file verifies the protocol data container's round trips, corruption rejection, required sections, and bundled table content
// A regenerated tables.gz can replace the bundled one, and the reader parses it by the same rules

package protocoldata_test

import (
	"encoding/json"
	"testing"

	"openfield/internal/gamedata"
	"openfield/protocoldata"
)

// TestContainerRoundTrip 验证容器读写、未知段跳过与未知行字段保留
//
// TestContainerRoundTrip verifies container round trips, unknown section skipping, and unknown row field preservation
func TestContainerRoundTrip(t *testing.T) {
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

	// 把版本号改成读取端不支持的取值，替换后仍保留原有时长字段布局
	//
	// Rewrite the version to an unsupported value while keeping the rest of the layout intact
	badVersion := append([]byte(nil), valid...)
	badVersion[4] = 0x02
	if _, err := protocoldata.Decode(badVersion); err == nil {
		t.Fatalf("unsupported container version: expected an error, got nil")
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

// TestBundledDataContainsRequiredSections 验证仓库中的 tables.gz 带有全部必需段与两张文本子表
//
// TestBundledDataContainsRequiredSections verifies the bundled tables.gz carries every required section and both text sub-tables
func TestBundledDataContainsRequiredSections(t *testing.T) {
	data, err := protocoldata.Load()
	if err != nil {
		t.Fatalf("load bundled protocol data: %v", err)
	}
	if len(data.NetDescriptors()) == 0 {
		t.Fatalf("bundled data has no net_descriptors section")
	}
	if len(data.CfgDescriptors()) == 0 {
		t.Fatalf("bundled data has no cfg_descriptors section")
	}
	if data.SourceVersion() == "" {
		t.Fatalf("bundled data records an empty source version")
	}
	rows, ok := data.TableRows("Item.Item")
	if !ok || len(rows) == 0 {
		t.Fatalf("bundled data has no Item.Item rows, ok=%v", ok)
	}
	texts := data.Texts()
	for _, sheet := range []string{"StringItemText", "StringScene"} {
		if len(texts[sheet]) == 0 {
			t.Fatalf("bundled text section has no %s rows", sheet)
		}
	}
	if len(data.SceneRows()) == 0 {
		t.Fatalf("bundled data has no scene rows")
	}
	if len(data.MiniGameRows()) == 0 {
		t.Fatalf("bundled data has no mini game rows")
	}
}

// TestLoadProtocolDataBuildsIndexes 验证内置协议数据能构造成完整的运行期索引
//
// TestLoadProtocolDataBuildsIndexes verifies the bundled protocol data builds a complete set of runtime indexes
func TestLoadProtocolDataBuildsIndexes(t *testing.T) {
	data, err := protocoldata.Load()
	if err != nil {
		t.Fatalf("load bundled protocol data: %v", err)
	}
	tables, err := gamedata.LoadProtocolData(data)
	if err != nil {
		t.Fatalf("LoadProtocolData failed: %v", err)
	}
	if _, ok := tables.Items[10]; !ok {
		t.Fatalf("expected item 10 from the bundled data")
	}
	if len(tables.Scenes) == 0 || len(tables.Quests) == 0 || len(tables.Achieves) == 0 {
		t.Fatalf("expected non-empty scenes, quests, and achieves from the bundled data")
	}
	if _, ok := tables.SceneSpawnPoint(9999); !ok {
		t.Fatalf("expected main city spawn point from the bundled scene rows")
	}
}
