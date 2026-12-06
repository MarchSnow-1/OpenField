// 本文件定义外部协议数据的 OFPD 容器格式与只读访问接口
// 容器内的行集按表名索引，读取端按段类型分派解析
//
// This file defines the OFPD container format and read-only accessors for external protocol data
// Row sets in the container are indexed by table name, and the reader dispatches parsing by section type

package protocoldata

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// 容器布局如下，所有多字节整数均为小端序
// 变长字符串由 LEB128 长度前缀加原始字节组成，JSON 段载荷是名字到行数组的对象
//
// The container layout is listed below, where every multi-byte integer is little endian
// A variable-length string is a LEB128 length prefix followed by raw bytes, and a JSON section payload is an object mapping names to row arrays
//
//	魔数        4 字节     固定为 "OFPD"
//	格式版本    变长字符串 语义化版本，例如 1.1.0
//	来源版本    变长字符串 生成时的客户端资源版本
//	生产者版本  变长字符串 生成容器的工具版本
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

	// ContainerFormat 是本构建写入且要求的容器格式版本，遵循语义化版本
	// 主版本变化表示不兼容，次版本变化表示新增能力，修订版本变化表示修正
	//
	// ContainerFormat is the container format this build writes and requires, following semantic versioning
	// A major change is incompatible, a minor change adds capability and a patch change fixes behaviour
	ContainerFormat = "1.2.0"

	// MinSupportedFormat 是本构建接受的容器格式下限，同主版本内不低于它就是兼容的
	//
	// MinSupportedFormat is the floor this build accepts, and being at or above it within the same major is compatible
	MinSupportedFormat = ContainerFormat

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

// LoadFrom 从 path 读取并解码协议数据容器
// path 为空时返回错误，本包不提供任何内置数据
// 读取失败时错误包含 path 与读取环节，解码失败时错误包含 path 与解码环节
//
// LoadFrom reads and decodes the protocol data container at path
// An empty path returns an error because this package ships no built-in data
// A read failure names path and the read step, while a decode failure names path and the decode step
func LoadFrom(path string) (*Data, error) {
	if path == "" {
		return nil, errors.New("protocoldata: tables path must not be empty")
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("protocoldata: read %s: %w", path, err)
	}
	data, err := Decode(payload)
	if err != nil {
		return nil, fmt.Errorf("protocoldata: decode %s: %w", path, err)
	}
	return data, nil
}

// LoadFromEnv 按开发约定查找本地容器，先看 OPENFIELD_TABLES 环境变量，再看 ./protocoldata/tables.gz
// 两处都没有时返回错误，调用方据此跳过分依赖容器内容的测试
//
// LoadFromEnv looks for a local container by the development convention, checking OPENFIELD_TABLES first and then ./protocoldata/tables.gz
// It returns an error when neither exists so callers can skip tests that need container content
func LoadFromEnv() (*Data, error) {
	if path := strings.TrimSpace(os.Getenv("OPENFIELD_TABLES")); path != "" {
		return LoadFrom(path)
	}
	const fallback = "protocoldata/tables.gz"
	if _, err := os.Stat(fallback); err == nil {
		return LoadFrom(fallback)
	}
	return nil, fmt.Errorf("protocoldata: no container found, set OPENFIELD_TABLES or place one at %s", fallback)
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
	sourceVersion   string
	producerVersion string
	formatVersion   string
	raw             map[string][]byte
	rows            map[string]map[string][]map[string]any
	sections        []SectionInfo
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

// ProducerVersion 返回生成该容器的提取工具版本，v1 容器返回空字符串
//
// ProducerVersion returns the extractor version that produced the container, and a v1 container returns an empty string
func (d *Data) ProducerVersion() string {
	if d == nil {
		return ""
	}
	return d.producerVersion
}

// FormatVersion 返回容器格式版本，调用方据此判断是否满足最低要求
//
// FormatVersion returns the container format version so callers can check it against the minimum they require
func (d *Data) FormatVersion() string {
	if d == nil {
		return ""
	}
	return d.formatVersion
}

// CheckSupported 判断容器格式版本是否被本构建接受
// 主版本不同视为不兼容，同主版本内低于 MinSupportedFormat 视为过旧，其余情况接受
//
// CheckSupported reports whether this build accepts the container format version
// A different major is incompatible, a version below MinSupportedFormat within the same major is too old, and everything else is accepted
func CheckSupported(version string) error {
	got, err := parseFormatVersion(version)
	if err != nil {
		return fmt.Errorf("protocoldata: container version %q is not a full semantic version", version)
	}
	want, err := parseFormatVersion(ContainerFormat)
	if err != nil {
		return fmt.Errorf("protocoldata: build target version %q is not a full semantic version", ContainerFormat)
	}
	// 主版本必须一致，次版本不低于目标，次版本相同时修订版本不低于目标
	//
	// The major must match, the minor must not be below the target and the patch must not be below the target when the minor matches
	if got.major != want.major {
		return fmt.Errorf("protocoldata: container version %s is incompatible with this build target %s because the major versions differ", version, ContainerFormat)
	}
	if got.minor < want.minor {
		return fmt.Errorf("protocoldata: container version %s is below this build target %s because the minor version is lower, regenerate the container with a matching extractor", version, ContainerFormat)
	}
	if got.minor == want.minor && got.patch < want.patch {
		return fmt.Errorf("protocoldata: container version %s is below this build target %s because the patch version is lower, regenerate the container with a matching extractor", version, ContainerFormat)
	}
	return nil
}

// formatVersion 是拆开的语义化版本，只保留三个数值段
//
// formatVersion is a parsed semantic version holding its three numeric parts
type formatVersion struct {
	major int
	minor int
	patch int
}

// parseFormatVersion 把 x.y.z 拆成三段数值，缺段或非数字都视为格式不合法
//
// parseFormatVersion splits x.y.z into three numeric parts and treats a missing or non-numeric part as invalid
func parseFormatVersion(version string) (formatVersion, error) {
	if !isStrictSemver(version) {
		return formatVersion{}, errors.New("not a full semantic version")
	}
	parts := strings.Split(strings.TrimPrefix(canonicalVersion(version), "v"), ".")
	if len(parts) != 3 {
		return formatVersion{}, errors.New("not a full semantic version")
	}
	values := make([]int, 3)
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return formatVersion{}, err
		}
		values[i] = n
	}
	return formatVersion{major: values[0], minor: values[1], patch: values[2]}, nil
}

// isStrictSemver 要求版本串写全 主版本.次版本.修订版本，避免 x/mod 接受的简写混进容器
//
// isStrictSemver requires the full major.minor.patch spelling so the short form x/mod accepts never enters a container
func isStrictSemver(version string) bool {
	canonical := canonicalVersion(version)
	return semver.IsValid(canonical) && semver.Canonical(canonical) == canonical
}

// canonicalVersion 给缺少前缀的版本串补上 v，x/mod/semver 要求这个前缀
// 容器里存的是不带 v 的写法，报错与日志也沿用不带 v 的原文
//
// canonicalVersion adds the v prefix that x/mod/semver requires
// Containers store the plain spelling, and errors and logs keep that plain spelling as well
func canonicalVersion(version string) string {
	if version == "" || version[0] == 'v' {
		return version
	}
	return "v" + version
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

// Sections 返回按容器顺序排列的段描述，供调试与审阅工具展示
//
// Sections returns section descriptions in container order for debugging and review tools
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
	return EncodeWithProducer(sourceVersion, "", sections)
}

// EncodeWithProducer 把段集合序列化为 v2 容器，并记录生成它的提取工具版本
// 同样的输入产生同样的输出
//
// EncodeWithProducer serializes the sections into a v2 container and records the extractor version that produced it
// The same input produces the same output
func EncodeWithProducer(sourceVersion, producerVersion string, sections []Section) ([]byte, error) {
	if len(sections) > 0xFFFF {
		return nil, fmt.Errorf("protocoldata: too many sections: %d", len(sections))
	}
	var buf bytes.Buffer
	buf.WriteString(magic)
	var fixed [8]byte
	writeVarBytes(&buf, []byte(ContainerFormat))
	writeVarBytes(&buf, []byte(sourceVersion))
	writeVarBytes(&buf, []byte(producerVersion))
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
	versionBytes, err := cur.varBytes()
	if err != nil {
		return nil, err
	}
	version := string(versionBytes)
	got, err := parseFormatVersion(version)
	if err != nil {
		return nil, fmt.Errorf("protocoldata: container version %q is not a full semantic version", version)
	}
	want, err := parseFormatVersion(ContainerFormat)
	if err != nil {
		return nil, fmt.Errorf("protocoldata: build target version %q is not a full semantic version", ContainerFormat)
	}
	if got.major != want.major {
		return nil, fmt.Errorf("protocoldata: container version %s is incompatible with reader major %d", version, want.major)
	}
	sourceVersion, err := cur.varBytes()
	if err != nil {
		return nil, err
	}
	producerVersion, err := cur.varBytes()
	if err != nil {
		return nil, err
	}
	count, err := cur.u16()
	if err != nil {
		return nil, err
	}
	d := &Data{
		sourceVersion:   string(sourceVersion),
		producerVersion: string(producerVersion),
		formatVersion:   version,
		raw:             make(map[string][]byte),
		rows:            make(map[string]map[string][]map[string]any),
		sections:        make([]SectionInfo, 0, count),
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
