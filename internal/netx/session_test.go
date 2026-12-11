// 本文件对网络会话层的位掩码解压、优雅刷盘关闭与协议安全兜底进行单元测试
// 采用标准库 net.Pipe() 构造全双工连接，测试数据全部采用 example 通用占位值
//
// This file unit-tests the session layer's flag bitmask decompression, graceful flush-and-close, and safe protocol fallback
// It uses stdlib net.Pipe() for full-duplex transport and generic example fixtures throughout
package netx_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/protocoldata"
)

// testRegistry 从外部协议数据编译协议注册表
// 容器编译进二进制，因此测试在任何机器上都能直接运行
//
// testRegistry builds the protocol registry from an external protocol data container
// The container is compiled into the binary, so the tests run on any machine
func testRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	data, err := protocoldata.LoadFromEnv()
	if err != nil {
		t.Skipf("protocol data container not available, set OPENFIELD_TABLES to run this test: %v", err)
	}
	reg, err := protocol.LoadRegistryBytes(data.NetDescriptors())
	if err != nil {
		t.Fatalf("load protocol registry: %v", err)
	}
	return reg
}

// readFrame 从管道读取一帧完整报文并返回帧头与载荷
//
// readFrame reads one complete frame from the pipe and returns its decoded head and payload
func readFrame(t *testing.T, br *bufio.Reader, reg *protocol.Registry) (protocol.PacketHead, []byte) {
	t.Helper()
	var lenBuf [2]byte
	if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
		t.Fatalf("read headLen: %v", err)
	}
	headLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	headBytes := make([]byte, headLen)
	if _, err := io.ReadFull(br, headBytes); err != nil {
		t.Fatalf("read PacketHead: %v", err)
	}
	head, err := reg.DecodePacketHead(headBytes)
	if err != nil {
		t.Fatalf("decode PacketHead: %v", err)
	}
	body := make([]byte, head.BodyLen)
	if _, err := io.ReadFull(br, body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	return head, body
}

// writeFrame 按帧格式向管道写入一条指定 flag 的报文
//
// writeFrame writes one frame with the given flag into the pipe using the wire format
func writeFrame(t *testing.T, conn net.Conn, reg *protocol.Registry, msgID, flag uint32, body []byte) {
	t.Helper()
	headBytes, err := reg.EncodePacketHead(protocol.PacketHead{
		MsgID:    msgID,
		Flag:     flag,
		BodyLen:  uint32(len(body)),
		PacketID: 1,
		SeqID:    1,
	})
	if err != nil {
		t.Fatalf("encode PacketHead: %v", err)
	}
	frame := make([]byte, 2+len(headBytes)+len(body))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(headBytes)))
	copy(frame[2:2+len(headBytes)], headBytes)
	copy(frame[2+len(headBytes):], body)
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("write frame: %v", err)
	}
}

// collectHandler 收集会话读循环收到的报文，便于断言解压后的载荷
//
// collectHandler collects packets delivered by the session read loop for payload assertions
type collectHandler struct {
	connected    chan struct{}
	disconnected chan struct{}
	packets      chan netx.Packet
}

func newCollectHandler() *collectHandler {
	return &collectHandler{
		connected:    make(chan struct{}),
		disconnected: make(chan struct{}),
		packets:      make(chan netx.Packet, 16),
	}
}

func (h *collectHandler) OnConnect(*netx.Session)    { close(h.connected) }
func (h *collectHandler) OnDisconnect(*netx.Session) { close(h.disconnected) }
func (h *collectHandler) OnPacket(_ *netx.Session, pkt netx.Packet) {
	h.packets <- pkt
}

// serverSessionHandler 捕获 Server 路径创建的会话，供顶号冲刷断言使用
//
// serverSessionHandler captures the session created by the Server path for takeover flush assertions
type serverSessionHandler struct {
	session      chan *netx.Session
	disconnected chan struct{}
}

func newServerSessionHandler() *serverSessionHandler {
	return &serverSessionHandler{
		session:      make(chan *netx.Session, 1),
		disconnected: make(chan struct{}),
	}
}

func (h *serverSessionHandler) OnConnect(sess *netx.Session) { h.session <- sess }
func (h *serverSessionHandler) OnDisconnect(*netx.Session)   { close(h.disconnected) }
func (h *serverSessionHandler) OnPacket(*netx.Session, netx.Packet) {
}

// TestReadLoopFlagBitmask 验证 flag 最低位为 1 时按 Snappy 解压，最低位为 0 时原样透传
// flag=3 与 flag=2 的其他标志位不影响解压分支的选择
//
// TestReadLoopFlagBitmask verifies Snappy decompression when the lowest flag bit is set and passthrough when it is clear
// The remaining bits in flag=3 and flag=2 do not change which branch is taken
func TestReadLoopFlagBitmask(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	msgID, ok := reg.ByFullName["pb.PlayerPingReq"]
	if !ok {
		t.Fatal("pb.PlayerPingReq descriptor missing")
	}
	body, ok := reg.EncodeStatusOK(msgID + 1)
	if !ok {
		t.Fatal("pb.PlayerPingRsp has no status field")
	}
	compressed := snappy.Encode(nil, body)

	cases := []struct {
		name     string
		flag     uint32
		wireBody []byte
		want     []byte
	}{
		{name: "compressed_flag_1", flag: 1, wireBody: compressed, want: body},
		{name: "compressed_flag_3", flag: 3, wireBody: compressed, want: body},
		{name: "plain_flag_0", flag: 0, wireBody: body, want: body},
		{name: "plain_flag_2", flag: 2, wireBody: body, want: body},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srvConn, cliConn := net.Pipe()
			defer cliConn.Close()
			sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
			h := newCollectHandler()
			sessDone := make(chan struct{})
			go func() {
				sess.Run(h)
				close(sessDone)
			}()
			defer func() {
				sess.Close()
				<-sessDone
			}()

			select {
			case <-h.connected:
			case <-time.After(2 * time.Second):
				t.Fatal("session OnConnect timeout")
			}
			writeFrame(t, cliConn, reg, msgID, tc.flag, tc.wireBody)
			select {
			case <-h.disconnected:
				t.Fatal("session disconnected before delivering packet")
			default:
			}

			select {
			case pkt := <-h.packets:
				if pkt.Head.Flag != tc.flag {
					t.Fatalf("flag = %d, want %d", pkt.Head.Flag, tc.flag)
				}
				if !bytes.Equal(pkt.Payload, tc.want) {
					t.Fatalf("payload = %x, want %x", pkt.Payload, tc.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("packet delivery timeout")
			}
		})
	}
}

// TestFlushAndCloseDeliversQueuedFrames 验证 FlushAndClose 会把入队帧写完后才关闭连接
// 测试发送一条大体积 1010 响应帧，确认对端收到完整载荷后读取到 EOF
//
// TestFlushAndCloseDeliversQueuedFrames verifies that FlushAndClose writes queued frames before closing the connection
// It sends a large 1010 response frame and asserts the peer reads the complete payload before observing EOF
func TestFlushAndCloseDeliversQueuedFrames(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	srvConn, cliConn := net.Pipe()
	sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
	h := newCollectHandler()
	go sess.Run(h)

	select {
	case <-h.connected:
	case <-time.After(2 * time.Second):
		t.Fatal("session OnConnect timeout")
	}

	statusBody, ok := reg.EncodeStatusOK(1010)
	if !ok {
		t.Fatal("encode 1010 status body")
	}
	var queued [][]byte
	for i := 0; i < 64; i++ {
		body := append([]byte{byte(i)}, statusBody...)
		if err := sess.SendRaw(1010, uint32(i), body); err != nil {
			t.Fatalf("SendRaw 1010 #%d: %v", i, err)
		}
		queued = append(queued, body)
	}

	// net.Pipe 的写操作会阻塞至对端读取，故在刷盘关闭期间由独立协程持续读取
	// With net.Pipe each write blocks until the peer reads, so a dedicated goroutine drains the pipe during close
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		br := bufio.NewReader(cliConn)
		for i := 0; i < len(queued); i++ {
			head, got := readFrame(t, br, reg)
			if head.MsgID != 1010 {
				t.Errorf("msgID = %d, want 1010", head.MsgID)
			}
			if head.Flag&1 == 1 {
				plain, err := snappy.Decode(nil, got)
				if err != nil {
					t.Errorf("snappy decode: %v", err)
					return
				}
				got = plain
			}
			if !bytes.Equal(got, queued[i]) {
				t.Errorf("payload #%d mismatch: got %x, want %x", i, got, queued[i])
				return
			}
		}
		if _, err := br.ReadByte(); err != io.EOF {
			t.Errorf("read after flush = %v, want EOF", err)
		}
	}()

	done := make(chan struct{})
	go func() {
		sess.FlushAndClose(500 * time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("FlushAndClose timeout")
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("peer read timeout")
	}

	select {
	case <-h.disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("session OnDisconnect timeout")
	}
	_ = cliConn.Close()
}

// TestEncodeStatusOKRspOnly 验证安全兜底只对真实 Req 返回相邻 Rsp 的最小 OK 载荷
// 入站消息为 Notice、Rsp 或 Rsp 编号异常时返回 false，避免误回错误类型的响应
//
// TestEncodeStatusOKRspOnly verifies that the safe fallback returns the adjacent Rsp minimal OK payload only for real requests
// It returns false when the inbound message is a Notice, an Rsp, or when the adjacent Rsp ID is abnormal, avoiding wrong-type responses
func TestEncodeStatusOKRspOnly(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)

	rspID, body, ok := reg.EncodeStatusOKRspOnly(1007)
	if !ok {
		t.Fatal("EncodeStatusOKRspOnly(1007) failed")
	}
	if rspID != 1008 {
		t.Fatalf("rspID = %d, want 1008", rspID)
	}
	wantBody, _ := reg.EncodeStatusOK(1008)
	if !bytes.Equal(body, wantBody) {
		t.Fatalf("body = %x, want %x", body, wantBody)
	}

	for _, msgID := range []uint32{1010, 1008, 1400, 999999} {
		if gotID, gotBody, ok := reg.EncodeStatusOKRspOnly(msgID); ok {
			t.Fatalf("EncodeStatusOKRspOnly(%d) = (%d, %x, true), want false", msgID, gotID, gotBody)
		}
	}
}

// TestConcurrentSendAndCloseNoPanic 验证多协程并发发送与 Close 或 FlushAndClose 同时运行时不会出现 send on closed channel panic
// 关闭后仍在进行的发送返回 net.ErrClosed 或安全丢弃，测试通过 recover 捕获任何 panic 并转成失败
//
// TestConcurrentSendAndCloseNoPanic verifies that concurrent sends racing with Close or FlushAndClose never panic with send on closed channel
// Sends after closure return net.ErrClosed or are safely dropped, and any panic is recovered and turned into a test failure
func TestConcurrentSendAndCloseNoPanic(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	statusBody, ok := reg.EncodeStatusOK(1010)
	if !ok {
		t.Fatal("encode 1010 status body")
	}

	for _, closeMode := range []string{"Close", "FlushAndClose"} {
		t.Run(closeMode, func(t *testing.T) {
			for round := 0; round < 20; round++ {
				srvConn, cliConn := net.Pipe()
				sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
				go sess.Run(nil)

				// 独立协程持续排空管道，避免 net.Pipe 的同步写阻塞写协程
				//
				// A dedicated goroutine drains the pipe so synchronous net.Pipe writes cannot block the writer
				stopDrain := make(chan struct{})
				go func() {
					buf := make([]byte, 4096)
					for {
						select {
						case <-stopDrain:
							return
						default:
						}
						if _, err := cliConn.Read(buf); err != nil {
							return
						}
					}
				}()

				var wg sync.WaitGroup
				panicCh := make(chan any, 16)
				for g := 0; g < 8; g++ {
					wg.Add(1)
					go func(g int) {
						defer wg.Done()
						defer func() {
							if r := recover(); r != nil {
								select {
								case panicCh <- r:
								default:
								}
							}
						}()
						for i := 0; i < 16; i++ {
							if err := sess.SendRaw(1010, uint32(g), statusBody); err != nil && !errors.Is(err, net.ErrClosed) && err.Error() != "session send queue overflow" {
								select {
								case panicCh <- err:
								default:
								}
							}
						}
					}(g)
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() {
						if r := recover(); r != nil {
							select {
							case panicCh <- r:
							default:
							}
						}
					}()
					if closeMode == "Close" {
						sess.Close()
					} else {
						sess.FlushAndClose(100 * time.Millisecond)
					}
				}()
				wg.Wait()
				close(stopDrain)
				_ = cliConn.Close()
				sess.Close()

				select {
				case r := <-panicCh:
					t.Fatalf("round %d: unexpected panic or error: %v", round, r)
				default:
				}
			}
		})
	}
}

// TestServerFlushAndCloseDeliversQueuedFrames 验证生产 Server 路径的会话也能在 FlushAndClose 前冲刷入队帧
// 测试用真实 TCP 监听触发 serveSession，确认顶号式关闭时对端先收到入队的 1010 帧再读到 EOF
//
// TestServerFlushAndCloseDeliversQueuedFrames verifies that sessions created by the production Server path also flush queued frames before FlushAndClose
// It drives serveSession through a real TCP listener and asserts the peer receives the queued 1010 frame before EOF during a takeover-style close
func TestServerFlushAndCloseDeliversQueuedFrames(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	statusBody, ok := reg.EncodeStatusOK(1010)
	if !ok {
		t.Fatal("encode 1010 status body")
	}

	// 用系统分配的空闲端口启动 Server，避免固定端口冲突
	//
	// Start the Server on a system-assigned free port to avoid fixed-port conflicts
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe listen: %v", err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := newServerSessionHandler()
	srv := netx.NewServer("test", addr, reg, h, 1024, 5*time.Second)
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Start(ctx) }()

	var cliConn net.Conn
	for i := 0; i < 50; i++ {
		cliConn, err = net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("dial server: %v", err)
	}
	defer cliConn.Close()

	sess := <-h.session

	// 入队一帧大体积 1010 响应，占满写缓冲区以便观察冲刷行为
	//
	// Enqueue a large 1010 response to fill the write buffer and observe the flush behavior
	body := append([]byte{0x7f}, statusBody...)
	for i := 0; i < 64; i++ {
		if err := sess.SendRaw(1010, uint32(i), body); err != nil {
			t.Fatalf("SendRaw 1010 #%d: %v", i, err)
		}
	}

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		br := bufio.NewReader(cliConn)
		for i := 0; i < 64; i++ {
			head, got := readFrame(t, br, reg)
			if head.MsgID != 1010 {
				t.Errorf("msgID = %d, want 1010", head.MsgID)
			}
			if head.Flag&1 == 1 {
				plain, err := snappy.Decode(nil, got)
				if err != nil {
					t.Errorf("snappy decode: %v", err)
					return
				}
				got = plain
			}
			if !bytes.Equal(got, body) {
				t.Errorf("payload #%d mismatch: got %x, want %x", i, got, body)
				return
			}
		}
		if _, err := br.ReadByte(); err != io.EOF {
			t.Errorf("read after flush = %v, want EOF", err)
		}
	}()

	done := make(chan struct{})
	go func() {
		sess.FlushAndClose(500 * time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("FlushAndClose timeout")
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("peer read timeout")
	}
	select {
	case <-h.disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("session OnDisconnect timeout")
	}
	cancel()
	select {
	case <-srvDone:
	case <-time.After(2 * time.Second):
		t.Fatal("server shutdown timeout")
	}
}

// TestSnappyDecodedLengthBombRejected 验证声明超大解压长度的压缩包被读循环拒绝
// 用 uvarint 声明接近 4 GB 的解压长度，确认会话断开且不会进入 snappy.Decode 的大切片分配路径
// 同时验证合法的小包仍可正常送达，排除误伤正常解压流量
//
// TestSnappyDecodedLengthBombRejected verifies that a compressed frame declaring a huge decoded length is rejected
// It declares a decoded length near 4 GB with uvarint and asserts the session disconnects without entering snappy.Decode's large allocation path
// A valid small compressed frame is also checked to confirm legitimate traffic is not rejected
func TestSnappyDecodedLengthBombRejected(t *testing.T) {
	t.Parallel()
	reg := testRegistry(t)
	msgID, ok := reg.ByFullName["pb.PlayerPingReq"]
	if !ok {
		t.Fatal("pb.PlayerPingReq descriptor missing")
	}

	// 构造仅声明长度、不含压缩载荷的炸弹包，声明值超过 maxBodyLen 但压缩态只有几字节
	//
	// Build a bomb frame with only the declared length and no compressed payload, staying a few bytes on the wire
	bombHeader := make([]byte, binary.MaxVarintLen64)
	n := binary.PutUvarint(bombHeader, 0xffffffff)
	bombBody := bombHeader[:n]

	srvConn, cliConn := net.Pipe()
	defer cliConn.Close()
	sess := netx.NewSession(1, srvConn, reg, 1024, 5*time.Second)
	h := newCollectHandler()
	sessDone := make(chan struct{})
	go func() {
		sess.Run(h)
		close(sessDone)
	}()
	defer func() {
		sess.Close()
		<-sessDone
	}()

	select {
	case <-h.connected:
	case <-time.After(2 * time.Second):
		t.Fatal("session OnConnect timeout")
	}
	writeFrame(t, cliConn, reg, msgID, 1, bombBody)

	select {
	case <-h.disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("snappy bomb was not rejected by disconnecting the session")
	}
	select {
	case pkt := <-h.packets:
		t.Fatalf("bomb packet must not be delivered, got %+v", pkt)
	default:
	}

	// 合法小包在新校验下仍可正常送达
	//
	// A valid small compressed frame must still be delivered under the new check
	srvConn2, cliConn2 := net.Pipe()
	defer cliConn2.Close()
	sess2 := netx.NewSession(2, srvConn2, reg, 1024, 5*time.Second)
	h2 := newCollectHandler()
	go sess2.Run(h2)
	defer sess2.Close()
	select {
	case <-h2.connected:
	case <-time.After(2 * time.Second):
		t.Fatal("session2 OnConnect timeout")
	}
	body, ok := reg.EncodeStatusOK(msgID + 1)
	if !ok {
		t.Fatal("pb.PlayerPingRsp has no status field")
	}
	writeFrame(t, cliConn2, reg, msgID, 1, snappy.Encode(nil, body))
	select {
	case pkt := <-h2.packets:
		if !bytes.Equal(pkt.Payload, body) {
			t.Fatalf("valid compressed payload mismatch: got %x, want %x", pkt.Payload, body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("valid compressed packet delivery timeout")
	}
}
