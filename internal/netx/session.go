// 本文件实现 OpenField 的高性能 TCP 会话层，负责大端长度前缀拆包、PacketHead 编解码、Snappy 压缩与异步写缓冲
// 每个连接使用独立的读协程与带缓冲通道的写协程，避免业务广播或慢连接阻塞场景分片主循环
//
// This file implements the OpenField TCP session layer handling big-endian length-prefixed framing, PacketHead encoding, Snappy compression, and async write buffering
// Each connection runs dedicated reader and channel-backed writer goroutines so slow peers cannot stall scene shard loops
package netx

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/protocol"
)

const (
	maxHeadLen   = 4096
	maxBodyLen   = 2 * 1024 * 1024
	sendChanSize = 256
)

var debugLogging atomic.Bool

// SetDebug 切换全量报文调试日志开关，开启后输出包括心跳、移动同步与场景广播在内的全部收发报文
//
// SetDebug toggles verbose packet debug logging, outputting all inbound and outbound frames including pings, movement sync, and notices
func SetDebug(enabled bool) {
	debugLogging.Store(enabled)
}

// DebugEnabled 返回当前是否开启了全量报文调试日志
//
// DebugEnabled reports whether verbose packet debug logging is currently enabled
func DebugEnabled() bool {
	return debugLogging.Load()
}

// Packet 表示从客户端读入的一条已拆包且解压完成的原始游戏报文
//
// Packet represents a single unframed and decompressed incoming client message
type Packet struct {
	Head    protocol.PacketHead
	MsgName string
	Payload []byte
}

// Session 表示单条已建立的客户端 TCP 会话连接
//
// Session represents a single connected client TCP session
type Session struct {
	id              uint64
	conn            net.Conn
	reg             *protocol.Registry
	snappyThreshold int
	readTimeout     time.Duration

	sendCh       chan []byte
	sendMu       sync.RWMutex
	writeDone    chan struct{}
	writeStarted atomic.Bool
	closeOnce    sync.Once
	closed       atomic.Bool
	seq          atomic.Uint32

	mu       sync.RWMutex
	playerID uint32
	username string
	sceneID  uint32
	channel  uint32
}

// NewSession 初始化绑定 TCP 连接与协议注册表的会话对象
//
// NewSession initializes a session bound to a TCP connection and protocol registry
func NewSession(id uint64, conn net.Conn, reg *protocol.Registry, snappyThreshold int, readTimeout time.Duration) *Session {
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}
	return &Session{
		id:              id,
		conn:            conn,
		reg:             reg,
		snappyThreshold: snappyThreshold,
		readTimeout:     readTimeout,
		sendCh:          make(chan []byte, sendChanSize),
		writeDone:       make(chan struct{}),
		sceneID:         9999,
		channel:         1,
	}
}

// ID 返回服务端分配的唯一连接编号
//
// ID returns the server-assigned unique connection identifier
func (s *Session) ID() uint64 { return s.id }

// RemoteAddr 返回客户端对端地址字符串
//
// RemoteAddr returns the remote peer address string
func (s *Session) RemoteAddr() string { return s.conn.RemoteAddr().String() }

// BindPlayer 将玩家编号与名称绑定到当前会话
//
// BindPlayer associates a player ID and display name with this session
func (s *Session) BindPlayer(playerID uint32, username string) {
	s.mu.Lock()
	s.playerID = playerID
	s.username = username
	s.mu.Unlock()
}

// PlayerInfo 返回当前会话绑定的玩家编号与名称
//
// PlayerInfo returns the player ID and display name bound to this session
func (s *Session) PlayerInfo() (uint32, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerID, s.username
}

// SetLocation 更新玩家当前所在场景与频道编号
//
// SetLocation updates the session's current scene and channel IDs
func (s *Session) SetLocation(sceneID, channel uint32) {
	s.mu.Lock()
	s.sceneID = sceneID
	s.channel = channel
	s.mu.Unlock()
}

// Location 返回玩家当前所在场景与频道编号
//
// Location returns the session's current scene and channel IDs
func (s *Session) Location() (uint32, uint32) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sceneID, s.channel
}

// SendRaw 按 OverField TCP 帧格式封装二进制载荷并异步入队发送
// 登录与心跳回复（1002/1004/1006/1008）的 seq_id 置为 0，其余消息使用递增序列号
//
// SendRaw frames raw Protobuf payload bytes into an OverField TCP packet and queues it for async write
// Login and ping responses (1002/1004/1006/1008) set seq_id to 0 while other messages increment seq_id
func (s *Session) SendRaw(msgID, packetID uint32, body []byte) error {
	return s.sendRawInternal(msgID, packetID, body, true)
}

func (s *Session) sendRawInternal(msgID, packetID uint32, body []byte, allowDebugLog bool) error {
	if s.closed.Load() {
		return net.ErrClosed
	}
	if allowDebugLog && debugLogging.Load() {
		msgName := fmt.Sprintf("Msg_%d", msgID)
		if md, ok := s.reg.ByMsgID[msgID]; ok {
			msgName = string(md.Name())
		}
		bodyPreview := "{}"
		if len(body) > 0 {
			if _, _, jb, err := s.reg.DecodeBody(msgID, 0, body); err == nil && len(jb) > 0 {
				bodyPreview = string(jb)
			}
		}
		pid, _ := s.PlayerInfo()
		log.Printf("[debug] -> sess=%d pid=%d msg=%d (%s) pkt=%d bytes=%d body=%s", s.id, pid, msgID, msgName, packetID, len(body), bodyPreview)
	}
	flag := uint32(0)
	wireBody := body
	if s.snappyThreshold > 0 && len(body) > s.snappyThreshold {
		wireBody = snappy.Encode(nil, body)
		flag = 1
	}

	seqID := uint32(0)
	switch msgID {
	case 1002, 1004, 1006, 1008:
		seqID = 0
	default:
		seqID = s.seq.Add(1)
	}

	headBytes, err := s.reg.EncodePacketHead(protocol.PacketHead{
		MsgID:    msgID,
		Flag:     flag,
		BodyLen:  uint32(len(wireBody)),
		SeqID:    seqID,
		PacketID: packetID,
	})
	if err != nil {
		return fmt.Errorf("encode PacketHead for msg %d: %w", msgID, err)
	}

	frame := make([]byte, 2+len(headBytes)+len(wireBody))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(headBytes)))
	copy(frame[2:2+len(headBytes)], headBytes)
	copy(frame[2+len(headBytes):], wireBody)

	// 在读锁内二次确认关闭状态并非阻塞入队，关闭方需等待读锁释放后才会关闭通道
	//
	// Recheck the closed state under a read lock and enqueue non-blockingly, so the closer closes the channel only after readers finish
	s.sendMu.RLock()
	if s.closed.Load() {
		s.sendMu.RUnlock()
		return net.ErrClosed
	}
	select {
	case s.sendCh <- frame:
		s.sendMu.RUnlock()
		return nil
	default:
		s.sendMu.RUnlock()
		s.Close()
		return errors.New("session send queue overflow")
	}
}

// SendJSON 将 Go map 或结构体转为 JSON 后按 msgID 编码为 Protobuf 帧发送
//
// SendJSON marshals a Go value via JSON into the Protobuf descriptor for msgID and sends it
func (s *Session) SendJSON(msgID, packetID uint32, v any) error {
	jb, err := json.Marshal(v)
	if err != nil {
		log.Printf("[netx] session %d marshal json msg=%d failed: %v", s.id, msgID, err)
		return fmt.Errorf("marshal json for msg %d: %w", msgID, err)
	}
	body, err := s.reg.EncodeJSON(msgID, jb)
	if err != nil {
		log.Printf("[netx] session %d encode proto msg=%d failed: %v", s.id, msgID, err)
		return err
	}
	debug := debugLogging.Load()
	decision := decideOutlog(msgID, jb)
	if debug || decision.emit {
		msgName := fmt.Sprintf("Msg_%d", msgID)
		if md, ok := s.reg.ByMsgID[msgID]; ok {
			msgName = string(md.Name())
		}
		preview := ""
		if debug || decision.body {
			preview = string(jb)
			if !debug && len(preview) > 240 {
				preview = preview[:240] + "...(truncated)"
			}
		}
		pid, _ := s.PlayerInfo()
		prefix := "[game]"
		if debug {
			prefix = "[debug]"
		}
		statusField := ""
		if decision.status != "" {
			statusField = " status=" + decision.status
		}
		if preview == "" {
			log.Printf("%s -> sess=%d pid=%d msg=%d (%s) pkt=%d bytes=%d%s", prefix, s.id, pid, msgID, msgName, packetID, len(body), statusField)
		} else {
			log.Printf("%s -> sess=%d pid=%d msg=%d (%s) pkt=%d bytes=%d%s body=%s", prefix, s.id, pid, msgID, msgName, packetID, len(body), statusField, preview)
		}
	}
	return s.sendRawInternal(msgID, packetID, body, false)
}

// Close 幂等关闭底层网络连接并通知写协程退出
//
// Close idempotently shuts down the underlying TCP connection and stops the writer loop
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		// 写锁等待所有入队操作结束后才切换状态并关闭通道，避免向已关闭通道发送
		//
		// The write lock waits for in-flight enqueues before flipping the state and closing the channel, avoiding sends on a closed channel
		s.sendMu.Lock()
		s.closed.Store(true)
		close(s.sendCh)
		s.sendMu.Unlock()
		_ = s.conn.Close()
	})
}

// FlushAndClose 停止入队并等待写协程把已入队的帧写完后关闭连接
// 写协程未启动时直接跳过等待，超时后按 timeout 结束等待并关闭连接
// timeout 小于等于零时按 500 毫秒处理
//
// FlushAndClose stops queuing and waits for the writer to flush already queued frames before closing the connection
// It skips the wait when the writer was never started and stops waiting after timeout elapses
// A non-positive timeout is treated as 500 milliseconds
func (s *Session) FlushAndClose(timeout time.Duration) {
	s.closeOnce.Do(func() {
		// 写锁等待所有入队操作结束后才切换状态并关闭通道，写协程随后会冲刷残留帧
		//
		// The write lock waits for in-flight enqueues before flipping the state and closing the channel, letting the writer drain queued frames
		s.sendMu.Lock()
		s.closed.Store(true)
		close(s.sendCh)
		s.sendMu.Unlock()
	})
	if timeout <= 0 {
		timeout = 500 * time.Millisecond
	}
	if s.writeStarted.Load() {
		select {
		case <-s.writeDone:
		case <-time.After(timeout):
		}
	}
	_ = s.conn.Close()
}

// Run 启动当前会话的异步写协程并阻塞执行读循环，直至连接断开或出错
//
// Run starts the async writer goroutine and runs the blocking read loop until the session closes
func (s *Session) Run(handler Handler) {
	if handler != nil {
		handler.OnConnect(s)
	}
	go s.writeLoop()
	s.readLoop(func(cs *Session, pkt Packet) {
		if handler != nil {
			handler.OnPacket(cs, pkt)
		}
	})
	if handler != nil {
		handler.OnDisconnect(s)
	}
}

func (s *Session) writeLoop() {
	// 在读循环与写协程之外统一置位，使 Server.serveSession 等调用方无需重复标记写入已启动
	//
	// Mark the writer as started here so callers such as Server.serveSession do not need to set the flag separately
	s.writeStarted.Store(true)
	defer close(s.writeDone)
	bw := bufio.NewWriterSize(s.conn, 64*1024)
	for frame := range s.sendCh {
		if _, err := bw.Write(frame); err != nil {
			s.Close()
			return
		}
		// 若写队列中已有连续积压帧，一并批量刷入内核缓冲以减少系统调用次数
		//
		// Drain immediately queued frames into the same write buffer to reduce syscalls
		for i := 0; i < 32 && len(s.sendCh) > 0; i++ {
			next, ok := <-s.sendCh
			if !ok {
				break
			}
			if _, err := bw.Write(next); err != nil {
				s.Close()
				return
			}
		}
		if err := bw.Flush(); err != nil {
			s.Close()
			return
		}
	}
}

func (s *Session) readLoop(onPacket func(*Session, Packet)) {
	defer s.Close()
	br := bufio.NewReaderSize(s.conn, 64*1024)
	var lenBuf [2]byte

	for {
		if s.readTimeout > 0 {
			_ = s.conn.SetReadDeadline(time.Now().Add(s.readTimeout))
		}
		if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
			if !errors.Is(err, io.EOF) && !s.closed.Load() {
				log.Printf("[netx] session %d read headLen error: %v", s.id, err)
			}
			return
		}
		headLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if headLen == 0 || headLen > maxHeadLen {
			log.Printf("[netx] session %d invalid headLen=%d", s.id, headLen)
			return
		}
		headBytes := make([]byte, headLen)
		if _, err := io.ReadFull(br, headBytes); err != nil {
			return
		}
		head, err := s.reg.DecodePacketHead(headBytes)
		if err != nil {
			log.Printf("[netx] session %d decode PacketHead error: %v", s.id, err)
			return
		}
		if head.BodyLen > maxBodyLen {
			log.Printf("[netx] session %d body too large: %d", s.id, head.BodyLen)
			return
		}
		bodyBytes := make([]byte, head.BodyLen)
		if head.BodyLen > 0 {
			if _, err := io.ReadFull(br, bodyBytes); err != nil {
				return
			}
		}
		plain := bodyBytes
		if head.Flag&1 == 1 {
			// 解压前先读取 Snappy 声明长度，超限报文不进入 Decode 分配路径
			// Decode 会按声明长度直接 make 切片，仅按压缩态长度校验无法阻止小规模炸弹包
			//
			// Check the declared Snappy length before calling Decode so oversized frames never reach its allocation path
			// Decode allocates directly from the declared length, which compressed-size checks alone cannot bound
			declaredLen, lenErr := snappy.DecodedLen(bodyBytes)
			if lenErr != nil || declaredLen > maxBodyLen {
				log.Printf("[netx] session %d snappy decoded length rejected msg %d: declared=%d err=%v", s.id, head.MsgID, declaredLen, lenErr)
				return
			}
			plain, err = snappy.Decode(nil, bodyBytes)
			if err != nil {
				log.Printf("[netx] session %d snappy decode msg %d error: %v", s.id, head.MsgID, err)
				return
			}
			if len(plain) > maxBodyLen {
				log.Printf("[netx] session %d snappy decoded body too large: %d", s.id, len(plain))
				return
			}
		}
		name := fmt.Sprintf("Unknown_%d", head.MsgID)
		if md, ok := s.reg.ByMsgID[head.MsgID]; ok {
			name = string(md.Name())
		}
		onPacket(s, Packet{
			Head:    head,
			MsgName: name,
			Payload: plain,
		})
	}
}
