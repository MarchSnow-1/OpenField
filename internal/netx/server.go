// 本文件实现 OpenField 的 TCP 网关监听服务，负责接入客户端连接、派发会话读写协程并通知上层生命周期事件
//
// This file implements the OpenField TCP gateway listener responsible for accepting connections, launching session loops, and notifying lifecycle callbacks
package netx

import (
	"context"
	"log"
	"net"
	"sync/atomic"
	"time"

	"openfield/internal/protocol"
)

// Handler 定义上层游戏引擎或日志服需要实现的会话回调接口
//
// Handler defines session lifecycle and packet callbacks implemented by the game engine or log server
type Handler interface {
	OnConnect(sess *Session)
	OnPacket(sess *Session, pkt Packet)
	OnDisconnect(sess *Session)
}

// globalNextSessID 为进程内所有 TCP 网关（如 game-tcp 与 log-tcp）分配全局唯一的会话编号，避免多端口监听共享同一 Engine 时发生会话编号冲突
//
// globalNextSessID allocates process-wide unique session IDs across all TCP servers (such as game-tcp and log-tcp) so listeners sharing one Engine never collide on session IDs
var globalNextSessID atomic.Uint64

// Server 封装单端口 TCP 网关监听循环
//
// Server manages a TCP listener and dispatches accepted sessions to a Handler
type Server struct {
	tag             string
	addr            string
	reg             *protocol.Registry
	handler         Handler
	snappyThreshold int
	readTimeout     time.Duration
}

// NewServer 创建新的 TCP 网关监听实例
//
// NewServer constructs a TCP gateway listener instance
func NewServer(tag, addr string, reg *protocol.Registry, handler Handler, snappyThreshold int, readTimeout time.Duration) *Server {
	return &Server{
		tag:             tag,
		addr:            addr,
		reg:             reg,
		handler:         handler,
		snappyThreshold: snappyThreshold,
		readTimeout:     readTimeout,
	}
}

// Start 启动 TCP 监听并在 ctx 取消时停止接入新连接
//
// Start begins accepting TCP connections and stops cleanly when ctx is canceled
func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	log.Printf("[%s] TCP server listening on %s", s.tag, ln.Addr().String())

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("[%s] accept error: %v", s.tag, err)
			continue
		}
		id := globalNextSessID.Add(1)
		sess := NewSession(id, conn, s.reg, s.snappyThreshold, s.readTimeout)
		go s.serveSession(sess)
	}
}

func (s *Server) serveSession(sess *Session) {
	// 复用 Run 以共享写协程启动标记，保证顶号 FlushAndClose 会等待入队帧刷出
	//
	// Reuse Run to share the writer-start flag so takeover FlushAndClose waits for queued frames to flush
	sess.Run(s.handler)
}
