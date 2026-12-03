// 本文件定义仓库内置协议数据的 OFPD 容器格式与只读访问接口
// 容器内的行集按表名索引，读取端按段类型分派解析
//
// This file defines the OFPD container format and read-only accessors for the protocol data bundled with the repository
// Row sets in the container are indexed by table name, and the reader dispatches parsing by section type

package protocoldata

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// 容器布局如下，所有多字节整数均为小端序
// 变长字符串由 LEB128 长度前缀加原始字节组成，JSON 段载荷是名字到行数组的对象
//
// The container layout is listed below, where every multi-byte integer is little endian
// A variable-length string is a LEB128 length prefix followed by raw bytes, and a JSON section payload is an object mapping names to row arrays
//
//	魔数        4 字节     固定为 "OFPD"
//	容器版本    uint16    当前写入 1，读取端只接受自己支持的版本
//	来源版本    变长字符串 生成时的客户端资源版本
//	段数量      uint16    后续段条目个数
//	段名        变长字符串 例如 net_descriptors 或 tables
//	段类型      uint8     1 表示原始字节，2 表示 JSON 行集
//	未压缩长度  uint64    载荷解压后的字节数
//	压缩长度    uint64    载荷压缩后的字节数
//	载荷        gzip 压缩后的字节
const (
	// magic 是容器开头的 4 字节魔数
	//
	// magic is the 4-byte identifier at the start of the container
	magic = "OFPD"

	// containerVersion 是当前写入与支持的容器版本
	//
	// containerVersion is the container version written and supported right now
	containerVersion uint16 = 1

	// maxSectionBytes 限制单个段解压后的字节数，避免损坏文件触发超大内存分配
	//
	// maxSectionBytes caps the decompressed size of one section so a corrupt file cannot trigger a huge allocation
	maxSectionBytes = 512 << 20
)

// 段类型取值，未知类型由读取端跳过
//
// Section type values, where unknown types are skipped by the reader
const (
	// SectionRaw 表示段载荷是未经 JSON 包装的原始字节
	//
	// SectionRaw marks a section whose payload is raw bytes without JSON wrapping
	SectionRaw uint8 = 1

	// SectionJSONRows 表示段载荷是名字到 JSON 行数组的对象
	//
	// SectionJSONRows marks a section whose payload is an object mapping names to JSON row arrays
	SectionJSONRows uint8 = 2
)

// 已定义的段名，读取端遇到其他段名时按未知段处理
//
// Defined section names, while any other name is treated as an unknown section
const (
	// SectionNetDescriptors 存放协议 FileDescriptorSet，供 protocol.LoadRegistry 使用
	//
	// SectionNetDescriptors holds the protocol FileDescriptorSet consumed by protocol.LoadRegistry
	SectionNetDescriptors = "net_descriptors"

	// SectionCfgDescriptors 存放配置表 FileDescriptorSet，供 LoadSheet 构造动态消息
	//
	// SectionCfgDescriptors holds the config FileDescriptorSet used by LoadSheet to build dynamic messages
	SectionCfgDescriptors = "cfg_descriptors"

	// SectionTables 存放按表名分组的配置表行集
	//
	// SectionTables holds config table row sets grouped by table name
	SectionTables = "tables"

	// SectionTexts 存放文本子表行集，是后续扩充文本段的预留位置
	//
	// SectionTexts holds text sub-table row sets and reserves room for adding more text tables later
	SectionTexts = "texts"

	// SectionSceneAssets 存放场景与副本出生点以及小游戏场景索引
	//
	// SectionSceneAssets holds scene and dungeon spawn points plus mini game scene indexes
	SectionSceneAssets = "scene_assets"
)

// payload 是编译期嵌入的协议数据
//
// payload is the protocol data embedded at compile time
//
//go:embed tables.gz
var payload []byte

// Load 解压并解析内置协议数据
// 容器损坏、版本不匹配或缺少 tables 段时返回错误
//
// Load decompresses and parses the bundled protocol data
// It returns an error when the container is corrupt, the version does not match, or the tables section is missing
func Load() (*Data, error) {
	return Decode(payload)
}

// SectionInfo 描述容器中一个段的名字、类型、体积与解析后的内容
//
// SectionInfo describes the name, type, size, and parsed content of one container section
type SectionInfo struct {
	Name    string
	Type    uint8
	RawLen  uint64
	CompLen uint64
	// Raw 只对 SectionRaw 段填充
	//
	// Raw is populated only for SectionRaw sections
	Raw []byte
	// Rows 只对已识别的 SectionJSONRows 段填充
	//
	// Rows is populated only for recognized SectionJSONRows sections
	Rows map[string][]map[string]any
}

// Data 保存解析后的协议数据，读取方法在 nil 接收者上安全返回零值
//
// Data holds parsed protocol data, and its accessors return zero values on a nil receiver
type Data struct {
	sourceVersion string
	raw           map[string][]byte
	rows          map[string]map[string][]map[string]any
	sections      []SectionInfo
}

// SourceVersion 返回协议数据记录的客户端资源版本
//
// SourceVersion returns the client resource version recorded in the protocol data
func (d *Data) SourceVersion() string {
	if d == nil {
		return ""
	}
	return d.sourceVersion
}

// NetDescriptors 返回协议 FileDescriptorSet 的原始字节
//
// NetDescriptors returns the raw protocol FileDescriptorSet bytes
func (d *Data) NetDescriptors() []byte {
	if d == nil {
		return nil
	}
	return d.raw[SectionNetDescriptors]
}

// CfgDescriptors 返回配置表 FileDescriptorSet 的原始字节
//
// CfgDescriptors returns the raw config FileDescriptorSet bytes
func (d *Data) CfgDescriptors() []byte {
	if d == nil {
		return nil
	}
	return d.raw[SectionCfgDescriptors]
}

// TableRows 按表名返回 JSON 行集，表名形如 Item.Item 或 Shop.Pool
// 数据中不存在该表时返回 false
//
// TableRows returns the JSON row set of a table whose name looks like Item.Item or Shop.Pool
// It returns false when the protocol data has no such table
func (d *Data) TableRows(name string) ([]map[string]any, bool) {
	if d == nil {
		return nil, false
	}
	rows, ok := d.rows[SectionTables][name]
	if !ok {
		return nil, false
	}
	return rows, true
}

// Texts 返回文本段中全部子表，当前包含 StringItemText 与 StringScene
//
// Texts returns every sub-table in the text section, which currently holds StringItemText and StringScene
func (d *Data) Texts() map[string][]map[string]any {
	if d == nil {
		return map[string][]map[string]any{}
	}
	if rows, ok := d.rows[SectionTexts]; ok {
		return rows
	}
	return map[string][]map[string]any{}
}

// SceneRows 返回场景与副本出生点行集
//
// SceneRows returns the scene and dungeon spawn point rows
func (d *Data) SceneRows() []map[string]any {
	return d.assetRows("SceneConfig")
}

// MiniGameRows 返回小游戏场景索引行集
//
// MiniGameRows returns the mini game scene index rows
func (d *Data) MiniGameRows() []map[string]any {
	return d.assetRows("MiniGame")
}

func (d *Data) assetRows(name string) []map[string]any {
	if d == nil {
		return nil
	}
	return d.rows[SectionSceneAssets][name]
}

// Sections 返回按容器顺序排列的段描述，供 ofextract -inspect 等工具展示
//
// Sections returns section descriptions in container order for tools such as ofextract -inspect
func (d *Data) Sections() []SectionInfo {
	if d == nil {
		return nil
	}
	return d.sections
}

// Section 描述待写入容器的一个段
//
// Section describes one section to write into a container
type Section struct {
	Name    string
	Type    uint8
	Payload []byte
}

// Encode 按 OFPD 布局序列化段列表并在写出前压缩每个段
// 同样的输入产生同样的输出
//
// Encode serializes the sections into the OFPD layout and compresses each payload before writing
// The same input produces the same output
func Encode(sourceVersion string, sections []Section) ([]byte, error) {
	if len(sections) > 0xFFFF {
		return nil, fmt.Errorf("protocoldata: too many sections: %d", len(sections))
	}
	var buf bytes.Buffer
	buf.WriteString(magic)
	var fixed [8]byte
	binary.LittleEndian.PutUint16(fixed[:2], containerVersion)
	buf.Write(fixed[:2])
	writeVarBytes(&buf, []byte(sourceVersion))
	binary.LittleEndian.PutUint16(fixed[:2], uint16(len(sections)))
	buf.Write(fixed[:2])
	for _, s := range sections {
		if s.Name == "" {
			return nil, errors.New("protocoldata: section name must not be empty")
		}
		// 写出端允许未知类型，读取端遇到未来新增的类型会直接跳过
		//
		// The writer allows unknown types, and the reader skips types added in the future
		if s.Type == 0 {
			return nil, fmt.Errorf("protocoldata: section %s has type 0", s.Name)
		}
		comp, err := compress(s.Payload)
		if err != nil {
			return nil, fmt.Errorf("protocoldata: compress section %s: %w", s.Name, err)
		}
		writeVarBytes(&buf, []byte(s.Name))
		buf.WriteByte(s.Type)
		binary.LittleEndian.PutUint64(fixed[:8], uint64(len(s.Payload)))
		buf.Write(fixed[:8])
		binary.LittleEndian.PutUint64(fixed[:8], uint64(len(comp)))
		buf.Write(fixed[:8])
		buf.Write(comp)
	}
	return buf.Bytes(), nil
}

// Decode 解析 OFPD 容器
// 未知段名与未知段类型会被跳过，因此新增段不会让旧读取端失败
//
// Decode parses an OFPD container
// Unknown section names and types are skipped, so adding a section does not break an older reader
func Decode(payload []byte) (*Data, error) {
	if len(payload) < len(magic)+2 {
		return nil, fmt.Errorf("protocoldata: payload too short: %d bytes", len(payload))
	}
	if string(payload[:len(magic)]) != magic {
		return nil, fmt.Errorf("protocoldata: bad magic %q", payload[:len(magic)])
	}
	cur := &cursor{buf: payload, off: len(magic)}
	version, err := cur.u16()
	if err != nil {
		return nil, err
	}
	if version != containerVersion {
		return nil, fmt.Errorf("protocoldata: unsupported container version %d, this reader supports %d", version, containerVersion)
	}
	sourceVersion, err := cur.varBytes()
	if err != nil {
		return nil, err
	}
	count, err := cur.u16()
	if err != nil {
		return nil, err
	}
	d := &Data{
		sourceVersion: string(sourceVersion),
		raw:           make(map[string][]byte),
		rows:          make(map[string]map[string][]map[string]any),
		sections:      make([]SectionInfo, 0, count),
	}
	for i := 0; i < int(count); i++ {
		name, err := cur.varBytes()
		if err != nil {
			return nil, err
		}
		sectionType, err := cur.u8()
		if err != nil {
			return nil, err
		}
		rawLen, err := cur.u64()
		if err != nil {
			return nil, err
		}
		compLen, err := cur.u64()
		if err != nil {
			return nil, err
		}
		if rawLen > maxSectionBytes {
			return nil, fmt.Errorf("protocoldata: section %s declares %d bytes, above the %d byte cap", name, rawLen, maxSectionBytes)
		}
		comp, err := cur.take(int(compLen))
		if err != nil {
			return nil, err
		}
		info := SectionInfo{Name: string(name), Type: sectionType, RawLen: rawLen, CompLen: compLen}
		switch sectionType {
		case SectionRaw, SectionJSONRows:
			plain, err := decompress(comp, rawLen)
			if err != nil {
				return nil, fmt.Errorf("protocoldata: decompress section %s: %w", name, err)
			}
			if sectionType == SectionRaw {
				if knownRawSection(string(name)) {
					d.raw[string(name)] = plain
				}
				info.Raw = plain
				break
			}
			if knownRowsSection(string(name)) {
				parsed, err := parseRowSections(plain)
				if err != nil {
					return nil, fmt.Errorf("protocoldata: parse section %s: %w", name, err)
				}
				d.rows[string(name)] = parsed
				info.Rows = parsed
			}
		}
		d.sections = append(d.sections, info)
	}
	if _, ok := d.rows[SectionTables]; !ok {
		return nil, errors.New("protocoldata: missing tables section")
	}
	return d, nil
}

// knownRawSection 判断段名是否属于读取端认识的原始字节段
//
// knownRawSection reports whether a section name is a raw-byte section the reader understands
func knownRawSection(name string) bool {
	return name == SectionNetDescriptors || name == SectionCfgDescriptors
}

// knownRowsSection 判断段名是否属于读取端认识的行集段
//
// knownRowsSection reports whether a section name is a row-set section the reader understands
func knownRowsSection(name string) bool {
	return name == SectionTables || name == SectionTexts || name == SectionSceneAssets
}

// parseRowSections 把行集段载荷解析成名字到行数组的对象
// 某个名字下的值不是行数组时返回错误，避免数据损坏被静默当成空表
//
// parseRowSections parses a row-set section payload into an object of names to row arrays
// A value that is not a row array under a name makes it fail, so corruption is not silently treated as an empty table
func parseRowSections(plain []byte) (map[string][]map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.UseNumber()
	var top map[string]any
	if err := dec.Decode(&top); err != nil {
		return nil, err
	}
	out := make(map[string][]map[string]any, len(top))
	for name, value := range top {
		arr, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("%s is not a row array", name)
		}
		rows := make([]map[string]any, 0, len(arr))
		for i, item := range arr {
			row, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s row %d is not an object", name, i)
			}
			rows = append(rows, row)
		}
		out[name] = rows
	}
	return out, nil
}

func compress(plain []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(plain); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decompress(comp []byte, rawLen uint64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(comp))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	plain, err := io.ReadAll(io.LimitReader(zr, int64(rawLen)+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(plain)) != rawLen {
		return nil, fmt.Errorf("decompressed %d bytes, header declares %d", len(plain), rawLen)
	}
	return plain, nil
}

func writeVarBytes(buf *bytes.Buffer, value []byte) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], uint64(len(value)))
	buf.Write(tmp[:n])
	buf.Write(value)
}

// cursor 在容器字节上顺序读取，越界时返回错误而不是 panic
//
// cursor reads container bytes sequentially and returns errors instead of panicking on overrun
type cursor struct {
	buf []byte
	off int
}

func (c *cursor) take(n int) ([]byte, error) {
	if n < 0 || c.off+n > len(c.buf) {
		return nil, io.ErrUnexpectedEOF
	}
	out := c.buf[c.off : c.off+n]
	c.off += n
	return out, nil
}

func (c *cursor) u8() (uint8, error) {
	raw, err := c.take(1)
	if err != nil {
		return 0, err
	}
	return raw[0], nil
}

func (c *cursor) u16() (uint16, error) {
	raw, err := c.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(raw), nil
}

func (c *cursor) u64() (uint64, error) {
	raw, err := c.take(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(raw), nil
}

func (c *cursor) varBytes() ([]byte, error) {
	length, n := binary.Uvarint(c.buf[c.off:])
	if n <= 0 {
		return nil, io.ErrUnexpectedEOF
	}
	c.off += n
	if length > uint64(len(c.buf)) {
		return nil, io.ErrUnexpectedEOF
	}
	return c.take(int(length))
}
