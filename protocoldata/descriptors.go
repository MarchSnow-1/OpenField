// 本文件把序列化的 FileDescriptorSet 编译成可查询的描述符注册表
// 文件描述符按依赖顺序分轮注册，未解析的文件留到下一轮重试
//
// This file compiles a serialized FileDescriptorSet into a queryable descriptor registry
// Files register in dependency passes, and unresolved files are retried in the next pass

package protocoldata

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// DescriptorFiles 把 FileDescriptorSet 的原始字节编译为文件描述符注册表
// 内置 descriptor.proto 会先注册，其余文件按依赖顺序分轮注册，存在无法解析的文件时返回错误
//
// DescriptorFiles compiles raw FileDescriptorSet bytes into a file descriptor registry
// The built-in descriptor.proto is registered first, remaining files register in dependency passes, and unresolved files make it fail
func DescriptorFiles(raw []byte) (*protoregistry.Files, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("descriptor set is empty")
	}
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &fds); err != nil {
		return nil, fmt.Errorf("unmarshal FileDescriptorSet: %w", err)
	}
	files := new(protoregistry.Files)
	_ = files.RegisterFile(descriptorpb.File_google_protobuf_descriptor_proto)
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
			file, err := protodesc.NewFile(fd, files)
			if err != nil {
				next = append(next, fd)
				continue
			}
			if err := files.RegisterFile(file); err != nil {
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
		return nil, fmt.Errorf("unresolved proto files: %d (first: %s)", len(pending), pending[0].GetName())
	}
	return files, nil
}
