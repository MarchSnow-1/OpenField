// 本文件实现基于 FileDescriptorSet 的动态 Protobuf 协议注册表、MsgID 索引以及帧头和载荷解码
// 注册表从外部提供的 FileDescriptorSet加载描述符，无需 protoc 即可按 MsgID 解码网络报文
//
// This file implements a dynamic Protobuf protocol registry, MsgID index, and frame header/body decoder backed by FileDescriptorSet
// The registry loads descriptors from an external FileDescriptorSet and decodes network messages by MsgID without requiring protoc
package protocol

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

type PacketHead struct {
	MsgID          uint32
	Flag           uint32
	BodyLen        uint32
	SeqID          uint32
	PacketID       uint32
	TotalPackCount uint32
}

type Registry struct {
	Files       *protoregistry.Files
	ByMsgID     map[uint32]protoreflect.MessageDescriptor
	ByFullName  map[protoreflect.FullName]uint32
	PacketHeadD protoreflect.MessageDescriptor
}

// LoadRegistry 读取序列化的 FileDescriptorSet 文件并索引所有带有自定义 msg_id 选项的消息描述符
// 若描述集中缺少 PacketHead 或存在无法解析的 proto 依赖，则返回错误
//
// LoadRegistry loads a serialized FileDescriptorSet file and indexes every message carrying a custom msg_id option
// It returns an error when PacketHead is missing or when proto file dependencies cannot be resolved
func LoadRegistry(descriptorSetPath string) (*Registry, error) {
	raw, err := os.ReadFile(descriptorSetPath)
	if err != nil {
		return nil, fmt.Errorf("read descriptor set: %w", err)
	}
	reg, err := LoadRegistryBytes(raw)
	if err != nil {
		return nil, fmt.Errorf("load descriptor set %s: %w", descriptorSetPath, err)
	}
	return reg, nil
}

// LoadRegistryBytes 从内存中的 FileDescriptorSet 构造注册表
// 供外部协议数据的启动路径使用，避免为读取描述符而写临时文件
//
// LoadRegistryBytes builds the registry from an in-memory FileDescriptorSet
// so an external protocol data container startup path does not need a temporary file just to read descriptors
func LoadRegistryBytes(raw []byte) (*Registry, error) {
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &fds); err != nil {
		return nil, fmt.Errorf("unmarshal FileDescriptorSet: %w", err)
	}

	var msgIDExtNum protoreflect.FieldNumber
	for _, fd := range fds.File {
		for _, ext := range fd.Extension {
			if ext.GetName() == "msg_id" && (ext.GetExtendee() == ".google.protobuf.MessageOptions" || ext.GetExtendee() == "google.protobuf.MessageOptions") {
				msgIDExtNum = protoreflect.FieldNumber(ext.GetNumber())
			}
		}
	}

	// 预先注册内置 descriptor.proto，避免描述集省略标准导入时解析失败
	//
	// Pre-register standard google/protobuf/descriptor.proto so imports resolve when omitted from the descriptor set
	regFiles := new(protoregistry.Files)
	_ = regFiles.RegisterFile(descriptorpb.File_google_protobuf_descriptor_proto)

	// 多轮拓扑注册文件描述符，确保被导入文件先于依赖它的文件完成注册
	//
	// Register file descriptors across multiple passes so imported files are registered before their dependents
	pending := make([]*descriptorpb.FileDescriptorProto, 0, len(fds.File))
	for _, fd := range fds.File {
		if fd.GetName() == "google/protobuf/descriptor.proto" {
			continue
		}
		pending = append(pending, fd)
	}
	for pass := 0; pass < 16 && len(pending) > 0; pass++ {
		next := pending[:0]
		progressed := false
		for _, fd := range pending {
			f, err := protodesc.NewFile(fd, regFiles)
			if err != nil {
				next = append(next, fd)
				continue
			}
			if err := regFiles.RegisterFile(f); err != nil {
				return nil, fmt.Errorf("register file %s: %w", fd.GetName(), err)
			}
			progressed = true
		}
		pending = next
		if !progressed {
			break
		}
	}
	if len(pending) > 0 {
		return nil, fmt.Errorf("failed to resolve %d proto files (first: %s)", len(pending), pending[0].GetName())
	}

	reg := &Registry{
		Files:      regFiles,
		ByMsgID:    make(map[uint32]protoreflect.MessageDescriptor),
		ByFullName: make(map[protoreflect.FullName]uint32),
	}

	var walkMsgs func(msgs protoreflect.MessageDescriptors)
	walkMsgs = func(msgs protoreflect.MessageDescriptors) {
		for i := 0; i < msgs.Len(); i++ {
			md := msgs.Get(i)
			if md.Name() == "PacketHead" {
				reg.PacketHeadD = md
			}
			if msgIDExtNum != 0 {
				if opts := md.Options(); opts != nil {
					if id, ok := readUint32UnknownField(opts.ProtoReflect().GetUnknown(), msgIDExtNum); ok && id != 0 {
						reg.ByMsgID[id] = md
						reg.ByFullName[md.FullName()] = id
					}
				}
			}
			walkMsgs(md.Messages())
		}
	}

	regFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		walkMsgs(fd.Messages())
		return true
	})

	if reg.PacketHeadD == nil {
		return nil, errors.New("PacketHead message descriptor not found in the descriptor set")
	}
	return reg, nil
}

func readUint32UnknownField(raw protoreflect.RawFields, target protoreflect.FieldNumber) (uint32, bool) {
	b := []byte(raw)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return 0, false
		}
		b = b[n:]
		if num == target && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return 0, false
			}
			return uint32(v), true
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return 0, false
		}
		b = b[m:]
	}
	return 0, false
}

func (r *Registry) DecodePacketHead(headBytes []byte) (PacketHead, error) {
	msg := dynamicpb.NewMessage(r.PacketHeadD)
	if err := proto.Unmarshal(headBytes, msg); err != nil {
		return PacketHead{}, err
	}
	getU32 := func(name protoreflect.Name) uint32 {
		fd := r.PacketHeadD.Fields().ByName(name)
		if fd == nil {
			return 0
		}
		v := msg.Get(fd)
		switch fd.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			return uint32(v.Uint())
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			return uint32(v.Int())
		default:
			return 0
		}
	}
	return PacketHead{
		MsgID:          getU32("msg_id"),
		Flag:           getU32("flag"),
		BodyLen:        getU32("body_len"),
		SeqID:          getU32("seq_id"),
		PacketID:       getU32("packet_id"),
		TotalPackCount: getU32("total_pack_count"),
	}, nil
}

// DecodeBody 按 flag 的最低位判断是否执行 Snappy 解压并按 msgID 解码业务 Protobuf 载荷
// 其余位在客户端协议中表示可选标志，当前读取路径不对其做处理
// 当 msgID 未在注册表中找到时返回 Unknown_<id> 与解压后的原始载荷字节，不视为致命解码错误
//
// DecodeBody tests the lowest bit of flag for optional Snappy decompression and unmarshals the payload for msgID
// Higher bits denote optional flags in the client protocol and are not handled by the current read path
// When msgID is absent from the registry it returns Unknown_<id> along with the decompressed payload bytes without error
func (r *Registry) DecodeBody(msgID uint32, flag uint32, raw []byte) (string, *dynamicpb.Message, []byte, error) {
	payload := raw
	if flag&1 == 1 {
		var err error
		payload, err = snappy.Decode(nil, raw)
		if err != nil {
			return "", nil, nil, fmt.Errorf("snappy decode msg %d: %w", msgID, err)
		}
	}
	md, ok := r.ByMsgID[msgID]
	if !ok {
		return fmt.Sprintf("Unknown_%d", msgID), nil, payload, nil
	}
	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(payload, msg); err != nil {
		return string(md.Name()), nil, payload, fmt.Errorf("unmarshal %s: %w", md.Name(), err)
	}
	return string(md.Name()), msg, payload, nil
}

func MarshalJSON(msg proto.Message) ([]byte, error) {
	return protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: false,
	}.Marshal(msg)
}

func (r *Registry) EncodePacketHead(head PacketHead) ([]byte, error) {
	msg := dynamicpb.NewMessage(r.PacketHeadD)
	setU32 := func(name protoreflect.Name, val uint32) {
		if val == 0 {
			return
		}
		fd := r.PacketHeadD.Fields().ByName(name)
		if fd == nil {
			return
		}
		switch fd.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			msg.Set(fd, protoreflect.ValueOfUint32(val))
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			msg.Set(fd, protoreflect.ValueOfInt32(int32(val)))
		}
	}
	setU32("msg_id", head.MsgID)
	setU32("flag", head.Flag)
	setU32("body_len", head.BodyLen)
	setU32("seq_id", head.SeqID)
	setU32("packet_id", head.PacketID)
	setU32("total_pack_count", head.TotalPackCount)
	return proto.Marshal(msg)
}

// EncodeJSON 将 JSON 字节按 msgID 对应的 Protobuf 描述符编码为二进制载荷
// 使用 DiscardUnknown 以便在协议字段演进时忽略可选扩展键而不中断响应构造
//
// EncodeJSON marshals a JSON object into Protobuf wire bytes for the message descriptor registered at msgID
// DiscardUnknown is enabled so optional extra keys do not abort response encoding as schemas evolve
func (r *Registry) EncodeJSON(msgID uint32, jsonBytes []byte) ([]byte, error) {
	md, ok := r.ByMsgID[msgID]
	if !ok {
		return nil, fmt.Errorf("unknown msg_id %d", msgID)
	}
	msg := dynamicpb.NewMessage(md)
	if len(jsonBytes) > 0 {
		err := protojson.UnmarshalOptions{
			DiscardUnknown: true,
		}.Unmarshal(jsonBytes, msg)
		if err != nil {
			return nil, fmt.Errorf("unmarshal json for %s (%d): %w", md.Name(), msgID, err)
		}
	}
	return proto.Marshal(msg)
}

// EncodeStatusOK 为指定响应 msgID 构造仅包含 status=StatusCode_OK 的最小有效载荷
// 若该消息不存在或不包含 status 字段，则返回空字节切片和对应布尔标记
//
// EncodeStatusOK builds a minimal payload carrying status=StatusCode_OK for the given response msgID
// When the message descriptor is absent or has no status field, it returns empty bytes and false
func (r *Registry) EncodeStatusOK(msgID uint32) ([]byte, bool) {
	md, ok := r.ByMsgID[msgID]
	if !ok {
		return nil, false
	}
	msg := dynamicpb.NewMessage(md)
	fd := md.Fields().ByName("status")
	if fd != nil && fd.Kind() == protoreflect.EnumKind {
		if ev := fd.Enum().Values().ByName("StatusCode_OK"); ev != nil {
			msg.Set(fd, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
	b, err := proto.Marshal(msg)
	if err != nil {
		return nil, false
	}
	return b, true
}

// EncodeStatusOKRspOnly 在未路由的请求消息上做安全兜底，返回按相邻 msgID 推导出的响应编号与最小 OK 载荷
// 仅当入站消息以 Req 结尾、相邻 msgID 存在且以 Rsp 结尾时才返回成功，该分支对 Notice 与无关消息类型不返回载荷
//
// EncodeStatusOKRspOnly provides a safe fallback for unrouted requests by deriving the response ID from the adjacent msgID
// It succeeds only when the inbound message ends with Req and the adjacent msgID exists and ends with Rsp, so that branch returns no payload for a Notice or an unrelated message type
func (r *Registry) EncodeStatusOKRspOnly(reqMsgID uint32) (uint32, []byte, bool) {
	reqMD, ok := r.ByMsgID[reqMsgID]
	if !ok || !strings.HasSuffix(string(reqMD.Name()), "Req") {
		return 0, nil, false
	}
	rspID := reqMsgID + 1
	rspMD, ok := r.ByMsgID[rspID]
	if !ok || !strings.HasSuffix(string(rspMD.Name()), "Rsp") {
		return 0, nil, false
	}
	body, ok := r.EncodeStatusOK(rspID)
	return rspID, body, ok
}

type OpcodeEntry struct {
	MsgID    uint32
	Name     string
	FullName string
}

func (r *Registry) SortedOpcodes() []OpcodeEntry {
	entries := make([]OpcodeEntry, 0, len(r.ByMsgID))
	for id, md := range r.ByMsgID {
		entries = append(entries, OpcodeEntry{
			MsgID:    id,
			Name:     string(md.Name()),
			FullName: string(md.FullName()),
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].MsgID < entries[j].MsgID })
	return entries
}
