// 本文件是 OpenField 的协议查看与网络报文离线解码命令行工具
// 支持列出全部网络协议 Opcode，以及将 .pcapng/.pcap 中的 TCP 流量重组并按 Snappy + Protobuf 还原为结构化 JSONL
//
// This file is the OpenField CLI for listing protocol opcodes and decoding offline .pcapng/.pcap files
// It reassembles TCP streams, unframes OverField packets, decompresses Snappy bodies, and emits structured JSONL
package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"openfield/internal/protocol"
	"openfield/pkg/pcapreader"
	"openfield/protocoldata"
)

// DecodedRecord 表示单条解码后的游戏报文记录，用于输出 JSONL 归档
//
// DecodedRecord represents a single decoded game packet emitted to JSONL output
type DecodedRecord struct {
	Timestamp string          `json:"timestamp"`
	Direction string          `json:"direction"`
	Stream    string          `json:"stream"`
	MsgID     uint32          `json:"msg_id"`
	MsgName   string          `json:"msg_name"`
	SeqID     uint32          `json:"seq_id"`
	PacketID  uint32          `json:"packet_id"`
	Flag      uint32          `json:"flag"`
	BodyLen   uint32          `json:"body_len"`
	Body      json.RawMessage `json:"body,omitempty"`
	RawHex    string          `json:"raw_hex,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// loadRegistry 加载网络协议注册表，同时支持外部协议数据容器与裸 FileDescriptorSet
// 两者通过文件头魔数区分，容器以 OFPD 开头，其余按裸描述符集交给文件加载路径
//
// loadRegistry loads the network protocol registry from either an external protocol data container container or a raw FileDescriptorSet
// The leading magic distinguishes them, since a container starts with OFPD and anything else goes through the file loader
func loadRegistry(path string) (*protocol.Registry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) >= 4 && string(raw[:4]) == "OFPD" {
		data, err := protocoldata.Decode(raw)
		if err != nil {
			return nil, fmt.Errorf("decode protocol data: %w", err)
		}
		return protocol.LoadRegistryBytes(data.NetDescriptors())
	}
	return protocol.LoadRegistry(path)
}

func main() {
	descPath := flag.String("desc", "", "Path to the protocol data container or a raw net_full_descriptor_set.bytes (required)")
	listOpcodes := flag.Bool("list-opcodes", false, "Print all MsgID -> ProtoName mappings from descriptor set and exit")
	pcapPath := flag.String("pcap", "", "Path to Wireshark .pcapng or .pcap capture file")
	serverPort := flag.Int("port", 11001, "Target OverField TCP game server port (0 = all ports)")
	serverHost := flag.String("host", "", "Optional target OverField TCP game server IP filter")
	outPath := flag.String("out", "", "Output JSONL file path (defaults to stdout summary)")
	redact := flag.Bool("redact", false, "Redact sensitive auth token/credential fields in decoded JSON")
	flag.Parse()

	if *descPath == "" {
		log.Fatal("-desc is required; provide an OFPD container or a raw net_full_descriptor_set.bytes")
	}
	reg, err := loadRegistry(*descPath)
	if err != nil {
		log.Fatalf("load protocol registry: %v", err)
	}

	if *listOpcodes {
		opcodes := reg.SortedOpcodes()
		fmt.Printf("Loaded %d network message opcodes from %s\n", len(opcodes), *descPath)
		for _, op := range opcodes {
			fmt.Printf("%5d  %-48s  (%s)\n", op.MsgID, op.Name, op.FullName)
		}
		return
	}

	if *pcapPath == "" {
		log.Fatal("please specify either -list-opcodes or -pcap <example.pcapng>")
	}

	segs, err := pcapreader.ReadTCPSegments(*pcapPath)
	if err != nil {
		log.Fatalf("read capture: %v", err)
	}
	log.Printf("Read %d TCP payload segments from %s", len(segs), *pcapPath)

	// 按端口和可选主机地址筛选目标连接并按单向流分组
	//
	// Filter target connections by port and optional host IP and group segments by unidirectional flow
	streams := make(map[pcapreader.StreamKey][]pcapreader.TCPSegment)
	for _, s := range segs {
		if *serverPort > 0 && int(s.SrcPort) != *serverPort && int(s.DstPort) != *serverPort {
			continue
		}
		if *serverHost != "" && s.SrcIP != *serverHost && s.DstIP != *serverHost {
			continue
		}
		key := pcapreader.StreamKey{
			SrcIP: s.SrcIP, SrcPort: s.SrcPort,
			DstIP: s.DstIP, DstPort: s.DstPort,
		}
		streams[key] = append(streams[key], s)
	}
	log.Printf("Matched %d unidirectional TCP streams (port=%d host=%q)", len(streams), *serverPort, *serverHost)

	var allRecords []DecodedRecord
	for key, segList := range streams {
		dir := "C->S"
		if *serverPort > 0 && int(key.SrcPort) == *serverPort {
			dir = "S->C"
		} else if *serverHost != "" && key.SrcIP == *serverHost {
			dir = "S->C"
		}
		streamLabel := fmt.Sprintf("%s:%d->%s:%d", key.SrcIP, key.SrcPort, key.DstIP, key.DstPort)
		chunks := pcapreader.ReassembleStream(segList)
		recs := decodeOverFieldStream(reg, chunks, dir, streamLabel, *redact)
		allRecords = append(allRecords, recs...)
	}

	sort.SliceStable(allRecords, func(i, j int) bool {
		return allRecords[i].Timestamp < allRecords[j].Timestamp
	})

	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			log.Fatalf("create output: %v", err)
		}
		defer f.Close()
		enc := json.NewEncoder(f)
		enc.SetEscapeHTML(false)
		for _, rec := range allRecords {
			if err := enc.Encode(rec); err != nil {
				log.Fatalf("write jsonl: %v", err)
			}
		}
		log.Printf("Wrote %d decoded OverField packets to %s", len(allRecords), *outPath)
	} else {
		for _, rec := range allRecords {
			fmt.Printf("[%s] %s msg=%4d %-36s seq=%-4d pkt=%-4d flag=%d len=%d\n",
				rec.Timestamp, rec.Direction, rec.MsgID, rec.MsgName, rec.SeqID, rec.PacketID, rec.Flag, rec.BodyLen)
		}
		log.Printf("Decoded %d OverField packets total", len(allRecords))
	}
}

func decodeOverFieldStream(reg *protocol.Registry, chunks []pcapreader.StreamChunk, dir, streamLabel string, redact bool) []DecodedRecord {
	var buf []byte
	var tsMap []struct {
		endOff int
		ts     time.Time
	}
	for _, c := range chunks {
		buf = append(buf, c.Data...)
		tsMap = append(tsMap, struct {
			endOff int
			ts     time.Time
		}{endOff: len(buf), ts: c.Timestamp})
	}

	lookupTS := func(off int) time.Time {
		for _, item := range tsMap {
			if off < item.endOff {
				return item.ts
			}
		}
		return time.Time{}
	}

	var recs []DecodedRecord
	pos := 0
	for pos+2 <= len(buf) {
		headLen := int(binary.BigEndian.Uint16(buf[pos : pos+2]))
		if headLen == 0 || headLen > 4096 || pos+2+headLen > len(buf) {
			break
		}
		head, err := reg.DecodePacketHead(buf[pos+2 : pos+2+headLen])
		if err != nil {
			break
		}
		bodyStart := pos + 2 + headLen
		bodyEnd := bodyStart + int(head.BodyLen)
		if bodyEnd > len(buf) {
			break
		}

		ts := lookupTS(pos).UTC().Format(time.RFC3339Nano)
		name, msg, plainBytes, decErr := reg.DecodeBody(head.MsgID, head.Flag, buf[bodyStart:bodyEnd])
		rec := DecodedRecord{
			Timestamp: ts,
			Direction: dir,
			Stream:    streamLabel,
			MsgID:     head.MsgID,
			MsgName:   name,
			SeqID:     head.SeqID,
			PacketID:  head.PacketID,
			Flag:      head.Flag,
			BodyLen:   head.BodyLen,
		}
		if decErr != nil {
			rec.Error = decErr.Error()
			rec.RawHex = hex.EncodeToString(buf[bodyStart:min(bodyEnd, bodyStart+128)])
		} else if msg != nil {
			jb, err := protocol.MarshalJSON(msg)
			if err != nil {
				rec.Error = err.Error()
			} else {
				if redact {
					jb = redactSensitiveJSON(jb)
				}
				rec.Body = jb
			}
		} else {
			rec.RawHex = hex.EncodeToString(plainBytes)
		}
		recs = append(recs, rec)
		pos = bodyEnd
	}
	return recs
}

// redactSensitiveJSON 递归脱敏认证令牌、密码与反作弊上报字段
//
// redactSensitiveJSON recursively masks authentication tokens, passwords, and anti-cheat payloads
func redactSensitiveJSON(raw []byte) []byte {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}
	redactMap(obj)
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func redactMap(m map[string]any) {
	for k, v := range m {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "token") || strings.Contains(lk, "password") || strings.Contains(lk, "secret") || lk == "fg_info" {
			m[k] = "[REDACTED]"
			continue
		}
		switch sub := v.(type) {
		case map[string]any:
			redactMap(sub)
		case []any:
			for _, elem := range sub {
				if sm, ok := elem.(map[string]any); ok {
					redactMap(sm)
				}
			}
		}
	}
}
