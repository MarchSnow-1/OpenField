package netx

import (
	"context"
	"net"
	"testing"
	"time"
)

type captureConnectHandler struct {
	ids chan uint64
}

func (h *captureConnectHandler) OnConnect(sess *Session) {
	h.ids <- sess.ID()
}

func (h *captureConnectHandler) OnPacket(*Session, Packet) {}
func (h *captureConnectHandler) OnDisconnect(*Session)     {}

// TestServerGlobalSessionIDsAcrossListeners 验证同一进程内多个 TCP 网关（如 game-tcp 与 log-tcp）分配全局唯一的会话编号
//
// TestServerGlobalSessionIDsAcrossListeners verifies that multiple TCP servers in the same process (such as game-tcp and log-tcp) allocate distinct session IDs
func TestServerGlobalSessionIDsAcrossListeners(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := &captureConnectHandler{ids: make(chan uint64, 4)}
	startServer := func(tag string) string {
		t.Helper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen probe for %s: %v", tag, err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()
		srv := NewServer(tag, addr, nil, h, 1024, 5*time.Second)
		go func() {
			_ = srv.Start(ctx)
		}()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return addr
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s did not start listening on %s", tag, addr)
		return ""
	}

	_ = startServer("game-tcp")
	_ = startServer("log-tcp")

	var id1, id2 uint64
	select {
	case id1 = <-h.ids:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first session ID")
	}
	select {
	case id2 = <-h.ids:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second session ID")
	}
	if id1 == 0 || id2 == 0 || id1 == id2 {
		t.Fatalf("expected distinct non-zero session IDs across listeners, got id1=%d id2=%d", id1, id2)
	}
}
