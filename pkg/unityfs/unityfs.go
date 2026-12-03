// 本文件实现 UnityFS 容器与 SerializedFile 中 TextAsset（classID 49）的只读提取
// 块解压使用 github.com/pierrec/lz4/v4 库处理 LZ4 与 LZ4HC 压缩块
//
// This file implements read-only extraction of TextAsset objects (classID 49) from UnityFS bundles and SerializedFile nodes
// Block decompression uses github.com/pierrec/lz4/v4 for LZ4 and LZ4HC chunks
package unityfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/pierrec/lz4/v4"
)

const (
	compNone  = 0
	compLZMA  = 1
	compLZ4   = 2
	compLZ4HC = 3

	classIDTextAsset = 49
)

// TextAsset 保存从 Unity AssetBundle 中提取出的单个文本或二进制资源
//
// TextAsset holds a single extracted Unity TextAsset consisting of m_Name and raw m_Script bytes
type TextAsset struct {
	Name string
	Data []byte
}

type blockInfo struct {
	uncompressedSize uint32
	compressedSize   uint32
	flags            uint16
}

type dirNode struct {
	offset int64
	size   int64
	flags  uint32
	path   string
}

type beReader struct {
	data []byte
	off  int
}

func (r *beReader) cstr() (string, error) {
	idx := bytes.IndexByte(r.data[r.off:], 0)
	if idx < 0 {
		return "", errors.New("unterminated cstring")
	}
	s := string(r.data[r.off : r.off+idx])
	r.off += idx + 1
	return s, nil
}

func (r *beReader) u16() (uint16, error) {
	if r.off+2 > len(r.data) {
		return 0, errors.New("eof u16")
	}
	v := binary.BigEndian.Uint16(r.data[r.off:])
	r.off += 2
	return v, nil
}

func (r *beReader) u32() (uint32, error) {
	if r.off+4 > len(r.data) {
		return 0, errors.New("eof u32")
	}
	v := binary.BigEndian.Uint32(r.data[r.off:])
	r.off += 4
	return v, nil
}

func (r *beReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *beReader) i64() (int64, error) {
	if r.off+8 > len(r.data) {
		return 0, errors.New("eof i64")
	}
	v := int64(binary.BigEndian.Uint64(r.data[r.off:]))
	r.off += 8
	return v, nil
}

func (r *beReader) align(n int) {
	rem := r.off % n
	if rem != 0 {
		r.off += n - rem
	}
}

func decompressChunk(compType uint32, src []byte, uncompSize int) ([]byte, error) {
	switch compType {
	case compNone:
		if len(src) != uncompSize {
			return nil, fmt.Errorf("uncompressed chunk size mismatch: got %d want %d", len(src), uncompSize)
		}
		out := make([]byte, len(src))
		copy(out, src)
		return out, nil
	case compLZ4, compLZ4HC:
		out := make([]byte, uncompSize)
		n, err := lz4.UncompressBlock(src, out)
		if err != nil {
			return nil, fmt.Errorf("lz4 uncompress block: %w", err)
		}
		if n != uncompSize {
			return nil, fmt.Errorf("lz4 output size mismatch: got %d want %d", n, uncompSize)
		}
		return out, nil
	case compLZMA:
		return nil, errors.New("LZMA UnityFS compression not implemented")
	default:
		return nil, fmt.Errorf("unsupported UnityFS compression type %d", compType)
	}
}

// ExtractTextAssets 解析指定 UnityFS 资源包并提取其中全部 TextAsset 对象
// 当前支持无压缩、LZ4 与 LZ4HC 压缩块，遇到 LZMA 或未知压缩类型时会返回错误
//
// ExtractTextAssets reads a UnityFS bundle file and extracts all TextAsset objects inside its SerializedFile nodes
// It supports uncompressed, LZ4, and LZ4HC chunks and returns an error for LZMA or unsupported compression modes
func ExtractTextAssets(bundlePath string) ([]TextAsset, error) {
	raw, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, err
	}
	r := &beReader{data: raw}
	sig, err := r.cstr()
	if err != nil || sig != "UnityFS" {
		return nil, fmt.Errorf("not a UnityFS bundle (sig=%q, err=%v)", sig, err)
	}
	version, err := r.u32()
	if err != nil {
		return nil, err
	}
	if _, err = r.cstr(); err != nil {
		return nil, err
	}
	if _, err = r.cstr(); err != nil {
		return nil, err
	}
	totalSize, err := r.i64()
	if err != nil {
		return nil, err
	}
	compInfoSize, err := r.u32()
	if err != nil {
		return nil, err
	}
	uncompInfoSize, err := r.u32()
	if err != nil {
		return nil, err
	}
	flags, err := r.u32()
	if err != nil {
		return nil, err
	}
	if version >= 7 {
		r.align(16)
	}

	blocksInfoAtEnd := (flags & 0x80) != 0
	var compBlocksInfo []byte
	var dataStart int
	if blocksInfoAtEnd {
		if int64(len(raw)) < totalSize {
			return nil, fmt.Errorf("truncated bundle: got %d want %d", len(raw), totalSize)
		}
		infoStart := int(totalSize) - int(compInfoSize)
		compBlocksInfo = raw[infoStart:int(totalSize)]
		dataStart = r.off
	} else {
		compBlocksInfo = raw[r.off : r.off+int(compInfoSize)]
		r.off += int(compInfoSize)
		dataStart = r.off
	}
	if (flags & 0x200) != 0 {
		rem := dataStart % 16
		if rem != 0 {
			dataStart += 16 - rem
		}
	}

	blocksInfoBytes, err := decompressChunk(flags&0x3F, compBlocksInfo, int(uncompInfoSize))
	if err != nil {
		return nil, fmt.Errorf("decompress blocksInfo: %w", err)
	}

	br := &beReader{data: blocksInfoBytes}
	// 跳过 16 字节 uncompressedDataHash 摘要字段
	//
	// Skip the 16-byte uncompressedDataHash digest field
	br.off += 16
	blockCount, err := br.i32()
	if err != nil {
		return nil, err
	}
	blocks := make([]blockInfo, blockCount)
	totalUncomp := 0
	for i := range blocks {
		u, err := br.u32()
		if err != nil {
			return nil, err
		}
		c, err := br.u32()
		if err != nil {
			return nil, err
		}
		f, err := br.u16()
		if err != nil {
			return nil, err
		}
		blocks[i] = blockInfo{uncompressedSize: u, compressedSize: c, flags: f}
		totalUncomp += int(u)
	}

	nodeCount, err := br.i32()
	if err != nil {
		return nil, err
	}
	nodes := make([]dirNode, nodeCount)
	for i := range nodes {
		o, err := br.i64()
		if err != nil {
			return nil, err
		}
		s, err := br.i64()
		if err != nil {
			return nil, err
		}
		f, err := br.u32()
		if err != nil {
			return nil, err
		}
		p, err := br.cstr()
		if err != nil {
			return nil, err
		}
		nodes[i] = dirNode{offset: o, size: s, flags: f, path: p}
	}

	// 将全部分块依次解压拼接为连续流，供目录节点按偏移切片读取
	//
	// Decompress all storage blocks into a contiguous byte stream for directory node slicing
	stream := make([]byte, 0, totalUncomp)
	cur := dataStart
	for idx, blk := range blocks {
		if cur+int(blk.compressedSize) > len(raw) {
			return nil, fmt.Errorf("block %d out of bounds", idx)
		}
		chunk, err := decompressChunk(uint32(blk.flags&0x3F), raw[cur:cur+int(blk.compressedSize)], int(blk.uncompressedSize))
		if err != nil {
			return nil, fmt.Errorf("decompress block %d: %w", idx, err)
		}
		stream = append(stream, chunk...)
		cur += int(blk.compressedSize)
	}

	var results []TextAsset
	for _, node := range nodes {
		// 目录标志位 bit 2（0x04）表示该节点为 SerializedFile
		//
		// Directory flag bit 2 (0x04) marks a SerializedFile node
		if (node.flags & 4) == 0 {
			continue
		}
		if node.offset < 0 || node.offset+node.size > int64(len(stream)) {
			continue
		}
		sfData := stream[node.offset : node.offset+node.size]
		assets, err := parseSerializedFileTextAssets(sfData)
		if err != nil {
			return nil, fmt.Errorf("parse SerializedFile %s: %w", node.path, err)
		}
		results = append(results, assets...)
	}
	return results, nil
}

type endianReader struct {
	data []byte
	off  int
	bo   binary.ByteOrder
}

func (r *endianReader) u8() (byte, error) {
	if r.off+1 > len(r.data) {
		return 0, errors.New("eof")
	}
	v := r.data[r.off]
	r.off++
	return v, nil
}

func (r *endianReader) i16() (int16, error) {
	if r.off+2 > len(r.data) {
		return 0, errors.New("eof")
	}
	v := int16(r.bo.Uint16(r.data[r.off:]))
	r.off += 2
	return v, nil
}

func (r *endianReader) u32() (uint32, error) {
	if r.off+4 > len(r.data) {
		return 0, errors.New("eof")
	}
	v := r.bo.Uint32(r.data[r.off:])
	r.off += 4
	return v, nil
}

func (r *endianReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *endianReader) i64() (int64, error) {
	if r.off+8 > len(r.data) {
		return 0, errors.New("eof")
	}
	v := int64(r.bo.Uint64(r.data[r.off:]))
	r.off += 8
	return v, nil
}

func (r *endianReader) cstr() (string, error) {
	idx := bytes.IndexByte(r.data[r.off:], 0)
	if idx < 0 {
		return "", errors.New("unterminated cstr")
	}
	s := string(r.data[r.off : r.off+idx])
	r.off += idx + 1
	return s, nil
}

func (r *endianReader) align4() {
	rem := r.off % 4
	if rem != 0 {
		r.off += 4 - rem
	}
}

func (r *endianReader) alignedBytes() ([]byte, error) {
	n, err := r.i32()
	if err != nil {
		return nil, err
	}
	if n < 0 || r.off+int(n) > len(r.data) {
		return nil, fmt.Errorf("invalid aligned byte len %d", n)
	}
	out := make([]byte, n)
	copy(out, r.data[r.off:r.off+int(n)])
	r.off += int(n)
	r.align4()
	return out, nil
}

func parseSerializedFileTextAssets(raw []byte) ([]TextAsset, error) {
	if len(raw) < 48 {
		return nil, errors.New("serialized file too short")
	}
	// SerializedFile 头部固定按大端编码，v22 及以上使用 64 位 fileSize 与 dataOffset
	//
	// SerializedFile headers use big-endian encoding, and version 22+ uses 64-bit fileSize and dataOffset fields
	version := binary.BigEndian.Uint32(raw[8:12])
	dataOffset := int64(binary.BigEndian.Uint32(raw[12:16]))
	endianFlag := raw[16]
	off := 20
	if version >= 22 {
		dataOffset = int64(binary.BigEndian.Uint64(raw[off+12 : off+20]))
		off += 28
	}

	var bo binary.ByteOrder = binary.LittleEndian
	if endianFlag != 0 {
		bo = binary.BigEndian
	}
	r := &endianReader{data: raw, off: off, bo: bo}

	if _, err := r.cstr(); err != nil {
		return nil, err
	}
	if _, err := r.i32(); err != nil {
		return nil, err
	}
	enableTypeTreeByte, err := r.u8()
	if err != nil {
		return nil, err
	}
	enableTypeTree := enableTypeTreeByte != 0

	typeCount, err := r.i32()
	if err != nil {
		return nil, err
	}
	typeClassIDs := make([]int32, typeCount)
	for i := 0; i < int(typeCount); i++ {
		classID, err := r.i32()
		if err != nil {
			return nil, err
		}
		typeClassIDs[i] = classID
		if _, err := r.u8(); err != nil {
			return nil, err
		}
		if _, err := r.i16(); err != nil {
			return nil, err
		}
		if classID == 114 {
			r.off += 16
		}
		r.off += 16
		if enableTypeTree {
			nodeCount, err := r.i32()
			if err != nil {
				return nil, err
			}
			strBufSize, err := r.i32()
			if err != nil {
				return nil, err
			}
			// Unity 19 及以上版本每个 TypeTreeNode 为 32 字节（增加了 8 字节 m_RefTypeHash）
			//
			// Unity format version 19+ uses 32-byte TypeTreeNode records with an extra 8-byte m_RefTypeHash
			nodeSize := 24
			if version >= 19 {
				nodeSize = 32
			}
			r.off += int(nodeCount)*nodeSize + int(strBufSize)
			if version >= 21 {
				depCount, err := r.i32()
				if err != nil {
					return nil, err
				}
				r.off += int(depCount) * 4
			}
		}
	}

	objCount, err := r.i32()
	if err != nil {
		return nil, err
	}
	var assets []TextAsset
	for i := 0; i < int(objCount); i++ {
		r.align4()
		if _, err := r.i64(); err != nil {
			return nil, err
		}
		var byteStart int64
		if version >= 22 {
			byteStart, err = r.i64()
		} else {
			var bs32 uint32
			bs32, err = r.u32()
			byteStart = int64(bs32)
		}
		if err != nil {
			return nil, err
		}
		byteSize, err := r.u32()
		if err != nil {
			return nil, err
		}
		typeID, err := r.i32()
		if err != nil {
			return nil, err
		}
		if int(typeID) < 0 || int(typeID) >= len(typeClassIDs) {
			continue
		}
		if typeClassIDs[typeID] != classIDTextAsset {
			continue
		}

		objStart := int(dataOffset + byteStart)
		objEnd := objStart + int(byteSize)
		if objStart < 0 || objEnd > len(raw) {
			continue
		}
		or := &endianReader{data: raw[objStart:objEnd], bo: bo}
		nameBytes, err := or.alignedBytes()
		if err != nil {
			continue
		}
		scriptBytes, err := or.alignedBytes()
		if err != nil {
			continue
		}
		assets = append(assets, TextAsset{
			Name: string(nameBytes),
			Data: scriptBytes,
		})
	}
	return assets, nil
}
