//go:build !windows

// 本文件在非 Windows 平台提供开启虚拟终端模式的空实现，让终端能力探测代码保持跨平台一致
// 非 Windows 终端默认支持 ANSI，这里无需修改系统状态
//
// This file provides a no-op virtual terminal enabler on non-Windows platforms so capability detection stays cross-platform
// Non-Windows terminals support ANSI by default, so no system state needs changing
package console

func enableVirtualTerminal() (bool, func()) {
	return false, func() {}
}
