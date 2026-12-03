// 本文件为外部测试包提供与内部测试包相同的共享静态表与协议注册表入口
//
// This file gives the external test package the same shared table and protocol registry entry points as the internal test package
package game_test

import (
	"testing"

	"openfield/internal/game"
	"openfield/internal/gamedata"
	"openfield/internal/protocol"
)

// sharedClientTables 在整轮测试内共享同一份静态表
// 实际解码由 game 包的测试辅助函数完成，因此两个测试包只保留一份表数据
//
// sharedClientTables shares one table set across the whole test run
// The actual decode lives in the game package test helper, so both test packages keep a single copy
func sharedClientTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	return game.SharedClientTables(t)
}

// freshClientTables 每次调用都返回一份独立的表，供会改动表内容的用例使用
//
// freshClientTables returns an independent table set on every call for cases that mutate tables
func freshClientTables(t *testing.T) *gamedata.Tables {
	t.Helper()
	return game.FreshClientTables(t)
}

// sharedClientRegistry 在整轮测试内共享同一份网络协议注册表
// 注册表同样由 game 包的测试辅助函数从外部协议数据编译而来
//
// sharedClientRegistry shares one network protocol registry across the whole test run
// The registry is also compiled from an external protocol data container by the game package test helper
func sharedClientRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	return game.SharedClientRegistry(t)
}
