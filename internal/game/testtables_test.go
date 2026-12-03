// 本文件提供整轮测试共享的静态表与网络协议注册表，两者都来自编译进二进制的协议数据容器
// 共享同一份容器减少重复解码带来的堆内存累积，测试因此也不再依赖本地客户端目录
//
// This file provides the static tables and network protocol registry shared across the whole test run, both built from the protocol data container compiled into the binary
// Sharing one container reduces heap growth from repeated decoding and removes the test suite's dependency on a local client directory
package game

import (
	"sync"
	"testing"

	"openfield/internal/gamedata"
	"openfield/internal/protocol"
	"openfield/protocoldata"
)

var (
	sharedDataOnce sync.Once
	sharedData     *protocoldata.Data
	sharedDataErr  error

	sharedClientOnce  sync.Once
	sharedClientValue *gamedata.Tables
	sharedClientErr   error

	sharedRegistryOnce  sync.Once
	sharedRegistryValue *protocol.Registry
	sharedRegistryErr   error
)

// bundledProtocolData 在整轮测试内共享同一份解码后的协议数据容器
// 表与注册表都从这份数据构造，容器因此只解压解析一次
//
// bundledProtocolData shares one decoded protocol data container across the whole test run
// Both tables and the registry are built from it, so the container is decompressed and parsed only once
func bundledProtocolData(t *testing.T) *protocoldata.Data {
	t.Helper()
	sharedDataOnce.Do(func() {
		sharedData, sharedDataErr = protocoldata.Load()
	})
	if sharedDataErr != nil {
		t.Fatalf("load bundled protocol data: %v", sharedDataErr)
	}
	return sharedData
}

// sharedClientTables 在整轮测试内共享同一份静态表
// 表从内置协议数据容器解码而来，因此测试不依赖本地客户端目录
//
// sharedClientTables shares one table set across the whole test run
// The tables are decoded from the bundled protocol data container, so tests need no local client directory
func sharedClientTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	sharedClientOnce.Do(func() {
		sharedClientValue, sharedClientErr = gamedata.LoadProtocolData(bundledProtocolData(t))
	})
	if sharedClientErr != nil {
		t.Fatalf("load gamedata from protocol data: %v", sharedClientErr)
	}
	return sharedClientValue
}

// freshClientTables 每次调用都解码出一份独立的表，供会改动表内容的测试使用
// 容器解码代价约几十毫秒，换来测试之间的相互隔离
//
// freshClientTables decodes an independent table set on every call for tests that mutate tables
// Decoding the container costs tens of milliseconds and keeps such tests isolated from each other
func freshClientTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	tables, err := gamedata.LoadProtocolData(bundledProtocolData(t))
	if err != nil {
		t.Fatalf("load gamedata from protocol data: %v", err)
	}
	return tables
}

// sharedClientRegistry 在整轮测试内共享同一份网络协议注册表
// 注册表从内置协议数据容器编译而来，测试因此不再依赖本地客户端目录
//
// sharedClientRegistry shares one network protocol registry across the whole test run
// The registry is compiled from the bundled protocol data container, so tests need no local client directory
func sharedClientRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	sharedRegistryOnce.Do(func() {
		sharedRegistryValue, sharedRegistryErr = protocol.LoadRegistryBytes(bundledProtocolData(t).NetDescriptors())
	})
	if sharedRegistryErr != nil {
		t.Fatalf("load protocol registry from protocol data: %v", sharedRegistryErr)
	}
	return sharedRegistryValue
}

// SharedClientTables 供外部测试包复用同一份共享静态表
// 内部与外部测试包共用一次解码，因此整轮测试只保留一份表数据
//
// SharedClientTables exposes the shared tables to the external test package
// Both test packages reuse one decode so the run keeps a single copy of the table data
func SharedClientTables(t *testing.T) *gamedata.Tables {
	return sharedClientTables(t)
}

// FreshClientTables 供外部测试包取得独立表，用于会改动表内容的用例
//
// FreshClientTables lets the external test package obtain an independent table set for mutating cases
func FreshClientTables(t *testing.T) *gamedata.Tables {
	return freshClientTables(t)
}

// SharedClientRegistry 供外部测试包复用同一份网络协议注册表
//
// SharedClientRegistry exposes the shared network protocol registry to the external test package
func SharedClientRegistry(t *testing.T) *protocol.Registry {
	return sharedClientRegistry(t)
}
