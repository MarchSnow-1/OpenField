// 本文件实现纯 Go 的 .pcapng 与经典 .pcap 报文文件读取及单向 IPv4 TCP 流重组
// 读取过程不依赖 CGO、libpcap 或 Npcap 开发头文件，可在 Windows 与 Linux 上离线解析 .pcapng/.pcap 文件
//
// This file implements pure-Go reading of .pcapng and classic .pcap capture files along with unidirectional IPv4 TCP stream reassembly
// The reader requires no CGO, libpcap, or Npcap SDK headers and decodes .pcapng/.pcap files offline on Windows and Linux
package pcapreader

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"time"
)

// TCPSegment 表示从报文文件中解析出的单个含载荷 IPv4 TCP 分段
//
// TCPSegment represents a single captured IPv4 TCP segment carrying payload bytes
type TCPSegment struct {
	Timestamp time.Time
	SrcIP     string
	DstIP     string
	SrcPort   uint16
	DstPort   uint16
	Seq       uint32
	Flags     uint8
	Payload   []byte
}

// StreamKey 唯一标识一条单向 TCP 数据流
//
// StreamKey uniquely identifies a unidirectional TCP flow
type StreamKey struct {
	SrcIP   string
	SrcPort uint16
	DstIP   string
	DstPort uint16
}

// StreamChunk 表示重组后按序排列的一段连续 TCP 字节流及其捕获时间戳
//
// StreamChunk represents an in-order contiguous slice of a reassembled TCP stream with its capture timestamp
type StreamChunk struct {
	Timestamp time.Time
	Data      []byte
}

// ReadTCPSegments 自动识别 .pcapng 或经典 .pcap 格式并提取全部带载荷的 IPv4 TCP 分段
//
// ReadTCPSegments auto-detects .pcapng or classic .pcap format and extracts all IPv4 TCP payload segments
func ReadTCPSegments(path string) ([]TCPSegment, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return nil, fmt.Errorf("read capture magic: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	m := binary.LittleEndian.Uint32(magic[:])
	switch m {
	case 0x0A0D0D0A:
		return readPcapNG(f)
	case 0xA1B2C3D4, 0xD4C3B2A1, 0xA1B23C4D, 0x4D3CB2A1:
		return readPcap(f)
	default:
		return nil, fmt.Errorf("unrecognized capture file magic: 0x%08x", m)
	}
}

func readPcap(r io.Reader) ([]TCPSegment, error) {
	var gh [24]byte
	if _, err := io.ReadFull(r, gh[:]); err != nil {
		return nil, err
	}
	magic := binary.LittleEndian.Uint32(gh[0:4])
	var bo binary.ByteOrder = binary.LittleEndian
	nano := false
	switch magic {
	case 0xA1B2C3D4:
		bo = binary.LittleEndian
	case 0xD4C3B2A1:
		bo = binary.BigEndian
	case 0xA1B23C4D:
		bo = binary.LittleEndian
		nano = true
	case 0x4D3CB2A1:
		bo = binary.BigEndian
		nano = true
	default:
		return nil, fmt.Errorf("invalid pcap magic 0x%08x", magic)
	}
	linkType := bo.Uint32(gh[20:24])

	var segs []TCPSegment
	var ph [16]byte
	for {
		if _, err := io.ReadFull(r, ph[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return segs, err
		}
		tsSec := bo.Uint32(ph[0:4])
		tsSub := bo.Uint32(ph[4:8])
		inclLen := bo.Uint32(ph[8:12])
		pkt := make([]byte, inclLen)
		if _, err := io.ReadFull(r, pkt); err != nil {
			return segs, err
		}
		var ts time.Time
		if nano {
			ts = time.Unix(int64(tsSec), int64(tsSub))
		} else {
			ts = time.Unix(int64(tsSec), int64(tsSub)*1000)
		}
		if seg, ok := parseLinkTCP(linkType, pkt, ts); ok {
			segs = append(segs, seg)
		}
	}
	return segs, nil
}

func readPcapNG(r io.Reader) ([]TCPSegment, error) {
	var segs []TCPSegment
	var linkTypes []uint32
	var tsResolutions []int64

	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return segs, err
		}
		blockType := binary.LittleEndian.Uint32(hdr[0:4])
		blockLen := binary.LittleEndian.Uint32(hdr[4:8])
		if blockLen < 12 {
			return segs, fmt.Errorf("invalid pcapng block len %d", blockLen)
		}
		bodyLen := int(blockLen) - 12
		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(r, body); err != nil {
			return segs, err
		}
		var trailer [4]byte
		if _, err := io.ReadFull(r, trailer[:]); err != nil {
			return segs, err
		}

		switch blockType {
		case 0x0A0D0D0A:
			// 遇到新的 Section Header Block 时重置接口表与时间戳精度表
			//
			// Reset the interface and timestamp resolution tables upon entering a new Section Header Block
			linkTypes = linkTypes[:0]
			tsResolutions = tsResolutions[:0]
		case 0x00000001:
			// 解析 Interface Description Block 中的链路类型与 if_tsresol 选项（默认微秒精度）
			//
			// Parse link type and optional if_tsresol (default microsecond resolution) from the Interface Description Block
			if len(body) >= 8 {
				lt := uint32(binary.LittleEndian.Uint16(body[0:2]))
				linkTypes = append(linkTypes, lt)
				tsRes := int64(1000)
				optOff := 8
				for optOff+4 <= len(body) {
					optCode := binary.LittleEndian.Uint16(body[optOff : optOff+2])
					optLen := int(binary.LittleEndian.Uint16(body[optOff+2 : optOff+4]))
					optOff += 4
					if optCode == 0 {
						break
					}
					if optCode == 9 && optLen >= 1 && optOff < len(body) {
						v := body[optOff]
						if (v & 0x80) == 0 {
							if v == 9 {
								tsRes = 1
							} else if v == 6 {
								tsRes = 1000
							} else if v == 3 {
								tsRes = 1_000_000
							}
						}
					}
					pad := (4 - (optLen % 4)) % 4
					optOff += optLen + pad
				}
				tsResolutions = append(tsResolutions, tsRes)
			}
		case 0x00000006:
			// 从 Enhanced Packet Block 提取接口编号、时间戳与原始链路帧
			//
			// Extract interface index, timestamp, and raw link-layer frame from an Enhanced Packet Block
			if len(body) < 20 {
				continue
			}
			ifID := int(binary.LittleEndian.Uint32(body[0:4]))
			tsHigh := uint64(binary.LittleEndian.Uint32(body[4:8]))
			tsLow := uint64(binary.LittleEndian.Uint32(body[8:12]))
			capLen := int(binary.LittleEndian.Uint32(body[12:16]))
			if 20+capLen > len(body) {
				continue
			}
			lt := uint32(1)
			tsRes := int64(1000)
			if ifID >= 0 && ifID < len(linkTypes) {
				lt = linkTypes[ifID]
				tsRes = tsResolutions[ifID]
			}
			ticks := (tsHigh << 32) | tsLow
			ns := int64(ticks) * tsRes
			ts := time.Unix(0, ns)
			if seg, ok := parseLinkTCP(lt, body[20:20+capLen], ts); ok {
				segs = append(segs, seg)
			}
		}
	}
	return segs, nil
}

func parseLinkTCP(linkType uint32, pkt []byte, ts time.Time) (TCPSegment, bool) {
	var ip []byte
	switch linkType {
	case 1:
		if len(pkt) < 14 {
			return TCPSegment{}, false
		}
		ethType := binary.BigEndian.Uint16(pkt[12:14])
		off := 14
		if ethType == 0x8100 && len(pkt) >= 18 {
			ethType = binary.BigEndian.Uint16(pkt[16:18])
			off = 18
		}
		if ethType != 0x0800 {
			return TCPSegment{}, false
		}
		ip = pkt[off:]
	case 0, 108:
		if len(pkt) < 4 {
			return TCPSegment{}, false
		}
		ip = pkt[4:]
	case 101:
		ip = pkt
	case 113:
		if len(pkt) < 16 {
			return TCPSegment{}, false
		}
		ip = pkt[16:]
	case 276:
		if len(pkt) < 20 {
			return TCPSegment{}, false
		}
		ip = pkt[20:]
	default:
		return TCPSegment{}, false
	}

	if len(ip) < 20 {
		return TCPSegment{}, false
	}
	ver := ip[0] >> 4
	if ver != 4 {
		return TCPSegment{}, false
	}
	ihl := int(ip[0]&0x0F) * 4
	totalLen := int(binary.BigEndian.Uint16(ip[2:4]))
	proto := ip[9]
	if proto != 6 || ihl < 20 || len(ip) < ihl {
		return TCPSegment{}, false
	}
	if totalLen > len(ip) || totalLen < ihl {
		totalLen = len(ip)
	}
	srcIP := net.IP(ip[12:16]).String()
	dstIP := net.IP(ip[16:20]).String()

	tcp := ip[ihl:totalLen]
	if len(tcp) < 20 {
		return TCPSegment{}, false
	}
	srcPort := binary.BigEndian.Uint16(tcp[0:2])
	dstPort := binary.BigEndian.Uint16(tcp[2:4])
	seq := binary.BigEndian.Uint32(tcp[4:8])
	dataOff := int(tcp[12]>>4) * 4
	flags := tcp[13]
	if dataOff < 20 || dataOff > len(tcp) {
		return TCPSegment{}, false
	}
	payload := tcp[dataOff:]
	if len(payload) == 0 {
		return TCPSegment{}, false
	}
	cp := make([]byte, len(payload))
	copy(cp, payload)
	return TCPSegment{
		Timestamp: ts,
		SrcIP:     srcIP,
		DstIP:     dstIP,
		SrcPort:   srcPort,
		DstPort:   dstPort,
		Seq:       seq,
		Flags:     flags,
		Payload:   cp,
	}, true
}

// ReassembleStream 按 TCP 相对序列号排序并去除重传重叠部分，返回有序字节块序列
// 当报文中存在 32 位序列号回绕且单流数据量小于 2GiB 时，int32 差值可正确保持前后顺序
//
// ReassembleStream sorts TCP segments by relative sequence number and strips overlapping retransmissions
// Using signed int32 sequence deltas handles 32-bit sequence wrap-around for streams under 2 GiB
func ReassembleStream(segs []TCPSegment) []StreamChunk {
	if len(segs) == 0 {
		return nil
	}
	baseSeq := segs[0].Seq
	type indexed struct {
		seg TCPSegment
		rel int64
	}
	items := make([]indexed, len(segs))
	for i, s := range segs {
		diff := int32(s.Seq - baseSeq)
		items[i] = indexed{seg: s, rel: int64(diff)}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].rel != items[j].rel {
			return items[i].rel < items[j].rel
		}
		return len(items[i].seg.Payload) > len(items[j].seg.Payload)
	})

	var chunks []StreamChunk
	cursor := items[0].rel
	for _, it := range items {
		end := it.rel + int64(len(it.seg.Payload))
		if end <= cursor {
			continue
		}
		startOff := int64(0)
		if it.rel < cursor {
			startOff = cursor - it.rel
		}
		chunks = append(chunks, StreamChunk{
			Timestamp: it.seg.Timestamp,
			Data:      it.seg.Payload[startOff:],
		})
		cursor = end
	}
	return chunks
}
