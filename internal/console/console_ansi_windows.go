//go:build windows

// 本文件在 Windows 上直接打开 stdout 的虚拟终端模式，用系统能力判断能否输出 ANSI 序列
// 环境变量在部分终端里为空，靠它猜测会把支持 ANSI 的终端误判为不支持并导致逐键追加提示符
//
// This file enables virtual terminal processing on stdout so ANSI support is decided by the console itself
// Environment variables are empty in some terminals, and guessing from them misclassifies ANSI-capable terminals and appends a prompt on every key
package console

import "golang.org/x/sys/windows"

// enableVirtualTerminal 尝试打开 stdout 的虚拟终端模式并返回恢复原模式的闭包
// GetConsoleMode 失败表示句柄不是控制台，SetConsoleMode 失败时写回原模式并返回 false
//
// enableVirtualTerminal tries to enable virtual terminal processing on stdout and returns a closure that restores the original mode
// A failed GetConsoleMode means the handle is not a console, and a failed SetConsoleMode restores the original mode and returns false
func enableVirtualTerminal() (bool, func()) {
	handle, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil || handle == windows.InvalidHandle {
		return false, func() {}
	}
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false, func() {}
	}
	const enableVT = 0x0004
	if mode&enableVT != 0 {
		return true, func() {}
	}
	if err := windows.SetConsoleMode(handle, mode|enableVT); err != nil {
		_ = windows.SetConsoleMode(handle, mode)
		return false, func() {}
	}
	return true, func() {
		_ = windows.SetConsoleMode(handle, mode)
	}
}
