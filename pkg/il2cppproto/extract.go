// 本文件从本地 Unity IL2CPP 客户端文件（GameAssembly.dll 与 global-metadata.dat）中提取 C# 编译器嵌入的 Protobuf FileDescriptorProto
// 本文件按目标 proto 名定位字符串字面量索引，扫描 PE 段中的加载指令并按 protobuf 校验重建描述符
//
// This file extracts C#-embedded Protobuf FileDescriptorProto definitions from local Unity IL2CPP client files (GameAssembly.dll and global-metadata.dat)
// It locates string literal indexes by target proto name, scans load instructions in PE sections, and rebuilds descriptors validated by protobuf
package il2cppproto

import (
	"bytes"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

const (
	metadataSanity       = 0xFAB11BAF
	usageTypeStringLit   = 5
	defaultB64ChunkWidth = 60
)

type pdataFunc struct {
	begin uint32
	end   uint32
}

// ExtractNetworkDescriptorSet 从指定客户端目录提取完整的 C# 网络协议 FileDescriptorSet（含 enum/common/player/scene_config）
// 若客户端文件缺失、metadata 魔数不匹配或某个目标 proto 无法通过 protobuf 反序列化校验，则返回错误
//
// ExtractNetworkDescriptorSet extracts the complete C# network FileDescriptorSet (enum, common, player, and scene_config) from a client directory
// It returns an error if files are missing, metadata sanity fails, or any target descriptor fails protobuf validation
func ExtractNetworkDescriptorSet(clientDir string, targetNames []string) (*descriptorpb.FileDescriptorSet, error) {
	metaPath := filepath.Join(clientDir, "launcher_Data", "il2cpp_data", "Metadata", "global-metadata.dat")
	gaPath := filepath.Join(clientDir, "GameAssembly.dll")

	literals, err := loadMetadataLiterals(metaPath)
	if err != nil {
		return nil, fmt.Errorf("load metadata literals: %w", err)
	}

	// 按目标 proto 文件名定位首个 Base64 切片对应的字符串字面量索引
	//
	// Match each target proto filename to the metadata string literal index of its opening Base64 chunk
	targetSet := make(map[string]bool, len(targetNames))
	for _, n := range targetNames {
		targetSet[n] = true
	}
	firstLitByProto := make(map[string]uint32)
	for idx, lit := range literals {
		if len(lit) < 20 || !isBase64Token(lit) {
			continue
		}
		if !strings.HasPrefix(lit, "C") {
			continue
		}
		dec, err := decodeBase64Prefix(lit)
		if err != nil || len(dec) < 4 || dec[0] != 0x0A {
			continue
		}
		nameLen := int(dec[1])
		if 2+nameLen > len(dec) {
			continue
		}
		protoName := string(dec[2 : 2+nameLen])
		if targetSet[protoName] {
			if _, exists := firstLitByProto[protoName]; !exists {
				firstLitByProto[protoName] = uint32(idx)
			}
		}
	}
	for _, name := range targetNames {
		if _, ok := firstLitByProto[name]; !ok {
			return nil, fmt.Errorf("opening Base64 literal for %s not found in global-metadata.dat", name)
		}
	}

	peFile, err := pe.Open(gaPath)
	if err != nil {
		return nil, fmt.Errorf("open GameAssembly.dll: %w", err)
	}
	defer peFile.Close()

	ilSec := peFile.Section("il2cpp")
	dataSec := peFile.Section(".data")
	pdataSec := peFile.Section(".pdata")
	if ilSec == nil || dataSec == nil || pdataSec == nil {
		return nil, errors.New("GameAssembly.dll missing expected il2cpp, .data, or .pdata section")
	}

	ilBytes, err := ilSec.Data()
	if err != nil {
		return nil, fmt.Errorf("read il2cpp section: %w", err)
	}
	dataBytes, err := dataSec.Data()
	if err != nil {
		return nil, fmt.Errorf("read .data section: %w", err)
	}
	pdataBytes, err := pdataSec.Data()
	if err != nil {
		return nil, fmt.Errorf("read .pdata section: %w", err)
	}

	funcs := parsePData(pdataBytes)

	// 在 .data 中为每个目标 proto 定位首个字面量的 metadataUsage 槽位 RVA
	//
	// Locate the .data RVA of the metadataUsage slot holding each target proto's opening literal token
	slotByProto := make(map[string]uint32, len(targetNames))
	for name, litIdx := range firstLitByProto {
		token := uint64(usageTypeStringLit)<<29 | uint64(litIdx)<<1 | 1
		var needle [8]byte
		binary.LittleEndian.PutUint64(needle[:], token)
		off := bytes.Index(dataBytes, needle[:])
		if off < 0 {
			return nil, fmt.Errorf("metadataUsage slot for %s (lit=%d) not found in .data", name, litIdx)
		}
		slotByProto[name] = dataSec.VirtualAddress + uint32(off)
	}

	// 单次扫描 il2cpp 代码段，同时找到全部目标 proto 首切片的指令位置
	//
	// Perform a single linear pass over the il2cpp code section to find the first reference to every target slot
	targetByVA := make(map[uint32]string, len(slotByProto))
	for name, va := range slotByProto {
		targetByVA[va] = name
	}
	hitRVAByProto := make(map[string]uint32, len(slotByProto))

	ilVA := ilSec.VirtualAddress
	limit := len(ilBytes) - 7
	for i := 0; i <= limit; i++ {
		b0 := ilBytes[i]
		if (b0 != 0x48 && b0 != 0x4C) || ilBytes[i+1] != 0x8B {
			continue
		}
		if (ilBytes[i+2] & 0xC7) != 0x05 {
			continue
		}
		disp := int32(binary.LittleEndian.Uint32(ilBytes[i+3 : i+7]))
		refVA := uint32(int64(ilVA+uint32(i)+7) + int64(disp))
		if name, ok := targetByVA[refVA]; ok {
			if _, seen := hitRVAByProto[name]; !seen {
				hitRVAByProto[name] = ilVA + uint32(i)
				if len(hitRVAByProto) == len(targetByVA) {
					break
				}
			}
		}
	}

	fds := &descriptorpb.FileDescriptorSet{}
	for _, name := range targetNames {
		hitRVA, ok := hitRVAByProto[name]
		if !ok {
			return nil, fmt.Errorf("reference to %s literal slot not found in il2cpp", name)
		}
		fn, ok := findFunction(funcs, hitRVA)
		if !ok {
			return nil, fmt.Errorf("enclosing .pdata function not found for %s at 0x%x", name, hitRVA)
		}
		fdp, err := reconstructFileDescriptor(name, ilBytes, ilVA, hitRVA, fn.end, dataBytes, dataSec.VirtualAddress, literals)
		if err != nil {
			return nil, fmt.Errorf("reconstruct %s: %w", name, err)
		}
		fds.File = append(fds.File, fdp)
	}
	return fds, nil
}

func loadMetadataLiterals(metaPath string) ([]string, error) {
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, err
	}
	if len(data) < 256 {
		return nil, errors.New("global-metadata.dat too small")
	}
	sanity := binary.LittleEndian.Uint32(data[0:4])
	if sanity != metadataSanity {
		return nil, fmt.Errorf("unexpected global-metadata.dat sanity: 0x%08x", sanity)
	}
	litOff := binary.LittleEndian.Uint32(data[8:12])
	litSize := binary.LittleEndian.Uint32(data[12:16])
	litDataOff := binary.LittleEndian.Uint32(data[16:20])

	count := int(litSize / 8)
	lits := make([]string, count)
	for i := 0; i < count; i++ {
		entryOff := int(litOff) + i*8
		length := binary.LittleEndian.Uint32(data[entryOff : entryOff+4])
		dataIdx := binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8])
		start := int(litDataOff) + int(dataIdx)
		end := start + int(length)
		if start >= 0 && end <= len(data) {
			lits[i] = string(data[start:end])
		}
	}
	return lits, nil
}

func parsePData(pdata []byte) []pdataFunc {
	n := len(pdata) / 12
	funcs := make([]pdataFunc, 0, n)
	for i := 0; i < n; i++ {
		off := i * 12
		b := binary.LittleEndian.Uint32(pdata[off : off+4])
		e := binary.LittleEndian.Uint32(pdata[off+4 : off+8])
		if b == 0 && e == 0 {
			break
		}
		funcs = append(funcs, pdataFunc{begin: b, end: e})
	}
	return funcs
}

func findFunction(funcs []pdataFunc, rva uint32) (pdataFunc, bool) {
	idx := sort.Search(len(funcs), func(i int) bool {
		return funcs[i].begin > rva
	}) - 1
	if idx >= 0 && funcs[idx].begin <= rva && rva < funcs[idx].end {
		return funcs[idx], true
	}
	return pdataFunc{}, false
}

func reconstructFileDescriptor(
	expectedName string,
	ilBytes []byte,
	ilVA uint32,
	startRVA uint32,
	endRVA uint32,
	dataBytes []byte,
	dataVA uint32,
	literals []string,
) (*descriptorpb.FileDescriptorProto, error) {
	startOff := int(startRVA - ilVA)
	endOff := int(endRVA - ilVA)
	if startOff < 0 || endOff > len(ilBytes) || startOff >= endOff {
		return nil, errors.New("invalid function slice range in il2cpp section")
	}

	// 依次收集静态构造函数内的 Base64 片段；protoc 生成的 C# 片段除最后一段外固定为 60 字节
	// IL2CPP 为数组元素赋值后会紧跟一次同字面量加载用于 GC 写屏障，此处按成对规则跳过写屏障重复加载，并用 protobuf 反序列化严格校验
	//
	// Collect Base64 chunks in order inside the static constructor; protoc C# output emits 60-char chunks until the final chunk
	// IL2CPP reloads the same literal once per array element for its GC write barrier, so skip paired barrier reloads and validate strictly with protobuf unmarshaling
	var chunks []string
	lastLitIdx := -1
	pairedReloadSkipped := false
	dataEndVA := dataVA + uint32(len(dataBytes))
	for i := startOff; i <= endOff-7; i++ {
		b0 := ilBytes[i]
		if (b0 != 0x48 && b0 != 0x4C) || ilBytes[i+1] != 0x8B {
			continue
		}
		if (ilBytes[i+2] & 0xC7) != 0x05 {
			continue
		}
		disp := int32(binary.LittleEndian.Uint32(ilBytes[i+3 : i+7]))
		refVA := uint32(int64(ilVA+uint32(i)+7) + int64(disp))
		if refVA < dataVA || refVA+8 > dataEndVA {
			continue
		}
		val := binary.LittleEndian.Uint64(dataBytes[refVA-dataVA : refVA-dataVA+8])
		if (val>>29) != usageTypeStringLit || (val&1) != 1 {
			continue
		}
		litIdx := int((val & 0x1FFFFFFF) >> 1)
		if litIdx < 0 || litIdx >= len(literals) {
			continue
		}
		if litIdx == lastLitIdx && !pairedReloadSkipped {
			pairedReloadSkipped = true
			continue
		}
		lastLitIdx = litIdx
		pairedReloadSkipped = false
		s := literals[litIdx]
		if s == "" || !isBase64Token(s) {
			if len(chunks) > 0 {
				break
			}
			continue
		}

		// 若前一片段已经出现 '=' 填充，说明 Base64 描述符已完成，后续字面量属于 GeneratedClrTypeInfo 的类名表
		//
		// If a previous chunk ended with '=' padding, the Base64 descriptor has ended and subsequent literals belong to GeneratedClrTypeInfo
		chunks = append(chunks, s)
		if len(s) != defaultB64ChunkWidth || strings.HasSuffix(s, "=") {
			if fdp, ok := tryDecodeDescriptor(chunks, expectedName); ok {
				return fdp, nil
			}
			// 若某段长度不足 60 但未能解码，说明前面已完整结束，回退一段再尝试一次
			//
			// If a short non-60-char string fails validation, pop it and test whether the preceding chunks already form a valid descriptor
			if len(chunks) > 1 {
				if fdp, ok := tryDecodeDescriptor(chunks[:len(chunks)-1], expectedName); ok {
					return fdp, nil
				}
			}
		}
	}

	// 兜底：若尾段长度恰好为 60 且无 '=' 填充，按当前收集的全部片段尝试验证
	//
	// Fallback: if the final chunk happened to be exactly 60 chars without '=' padding, validate the collected prefix
	for k := len(chunks); k >= 1; k-- {
		if fdp, ok := tryDecodeDescriptor(chunks[:k], expectedName); ok {
			return fdp, nil
		}
	}
	return nil, fmt.Errorf("failed to validate Base64 FileDescriptorProto for %s (%d candidate chunks)", expectedName, len(chunks))
}

func tryDecodeDescriptor(chunks []string, expectedName string) (*descriptorpb.FileDescriptorProto, bool) {
	joined := strings.Join(chunks, "")
	if len(joined)%4 != 0 {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(joined)
	if err != nil {
		return nil, false
	}
	var fdp descriptorpb.FileDescriptorProto
	if err := proto.Unmarshal(raw, &fdp); err != nil {
		return nil, false
	}
	if fdp.GetName() != expectedName {
		return nil, false
	}
	return &fdp, true
}

func isBase64Token(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' {
			continue
		}
		return false
	}
	return true
}

func decodeBase64Prefix(s string) ([]byte, error) {
	rem := len(s) % 4
	if rem != 0 {
		s += strings.Repeat("=", 4-rem)
	}
	return base64.StdEncoding.DecodeString(s)
}
