// 本文件验证默认模式出站日志规则：错误响应、关键业务响应、周期通知与 debug 全量
// This file verifies default-mode outbound logging rules for error responses, key business responses, periodic notices, and debug full logging
package netx

import (
	"bytes"
	"log"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"openfield/internal/protocol"
	"openfield/protocoldata"
)

// captureLogs 临时把标准库日志输出重定向到缓冲区，并在测试结束时恢复
// captureLogs temporarily redirects standard library log output to a buffer and restores it after the test
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	previous := log.Writer()
	buf := &bytes.Buffer{}
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	return buf
}

var (
	outlogSharedOnce sync.Once
	outlogSharedReg  *protocol.Registry
	// outlogLoadErr 记录容器缺失并在取注册表时跳过用例，outlogBuildErr 记录注册表构建失败并让用例失败
	//
	// outlogLoadErr records a missing container and skips when fetching the registry, while outlogBuildErr records a registry build failure and fails the case
	outlogLoadErr  error
	outlogBuildErr error
)

// outlogTestSession 构造基于管道与外部协议注册表的会话，读端由测试负责关闭
// 注册表整轮测试只构建一次，各个用例共享同一份只读注册表
//
// outlogTestSession builds a session over a pipe and the protocol registry, with the read end closed by the test
// The registry is built once per run and shared read-only across cases
func outlogTestSession(t *testing.T) *Session {
	t.Helper()
	outlogSharedOnce.Do(func() {
		data, err := protocoldata.LoadFromEnv()
		if err != nil {
			outlogLoadErr = err
			return
		}
		outlogSharedReg, outlogBuildErr = protocol.LoadRegistryBytes(data.NetDescriptors())
	})
	if outlogLoadErr != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", outlogLoadErr)
	}
	if outlogBuildErr != nil {
		t.Fatalf("load protocol registry: %v", outlogBuildErr)
	}
	reg := outlogSharedReg
	serverConn, clientConn := net.Pipe()
	t.Cleanup(func() { _ = clientConn.Close(); _ = serverConn.Close() })
	return NewSession(7, serverConn, reg, 0, time.Second)
}

func TestOutlogSkipsNormalNonKeyResponse(t *testing.T) {
	buf := captureLogs(t)
	SetDebug(false)
	t.Cleanup(func() { SetDebug(false) })
	sess := outlogTestSession(t)
	if err := sess.SendJSON(1122, 1, map[string]any{"status": "StatusCode_OK"}); err != nil {
		t.Fatalf("SendJSON: %v", err)
	}
	if got := buf.String(); got != "" {
		t.Fatalf("normal non-key response produced log: %q", got)
	}
}

func TestOutlogLogsErrorResponse(t *testing.T) {
	buf := captureLogs(t)
	SetDebug(false)
	t.Cleanup(func() { SetDebug(false) })
	sess := outlogTestSession(t)
	if err := sess.SendJSON(1122, 1, map[string]any{"status": "StatusCode_BAD_REQ", "nested": map[string]any{"status": "StatusCode_OK"}}); err != nil {
		t.Fatalf("SendJSON: %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "StatusCode_BAD_REQ") {
		t.Fatalf("error status missing from log: %q", got)
	}
	if !strings.Contains(got, "msg=1122") {
		t.Fatalf("msg ID missing from log: %q", got)
	}
}

func TestOutlogKeyResponseHasNoBody(t *testing.T) {
	buf := captureLogs(t)
	SetDebug(false)
	t.Cleanup(func() { SetDebug(false) })
	sess := outlogTestSession(t)
	const marker = "example-secret-body-marker"
	if err := sess.SendJSON(1746, 1, map[string]any{"status": "StatusCode_OK", "reward": marker}); err != nil {
		t.Fatalf("SendJSON: %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "msg=1746") || !strings.Contains(got, "StatusCode_OK") {
		t.Fatalf("key response log missing msg or status: %q", got)
	}
	if strings.Contains(got, marker) {
		t.Fatalf("key response log leaked body: %q", got)
	}
}

func TestOutlogSkipsPeriodicNotices(t *testing.T) {
	buf := captureLogs(t)
	SetDebug(false)
	t.Cleanup(func() { SetDebug(false) })
	sess := outlogTestSession(t)
	for _, msgID := range []uint32{1352, 2308} {
		if err := sess.SendJSON(msgID, 0, map[string]any{"status": "StatusCode_OK"}); err != nil {
			t.Fatalf("SendJSON(%d): %v", msgID, err)
		}
	}
	if got := buf.String(); got != "" {
		t.Fatalf("periodic notices produced logs: %q", got)
	}
}

func TestOutlogDebugLogsAllWithBody(t *testing.T) {
	buf := captureLogs(t)
	SetDebug(true)
	t.Cleanup(func() { SetDebug(false) })
	sess := outlogTestSession(t)
	const marker = "example-debug-body-marker"
	if err := sess.SendJSON(1352, 0, map[string]any{"status": "StatusCode_OK", "payload": marker}); err != nil {
		t.Fatalf("SendJSON: %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "[debug]") || !strings.Contains(got, marker) {
		t.Fatalf("debug log missing prefix or body: %q", got)
	}
}
