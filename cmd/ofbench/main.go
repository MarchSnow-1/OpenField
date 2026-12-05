// 本文件是 OpenField 的可复现性能压测命令行工具
// 使用项目自身协议注册表与 TCP 帧格式模拟真实客户端 按行为权重分布驱动上下行流量并输出双向结构化统计
//
// This file is the reproducible OpenField benchmark CLI
// It uses the project protocol registry and TCP framing to emulate real clients, drives traffic from a weighted behavior profile, and emits bidirectional structured statistics
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/protocol"
	"openfield/protocoldata"
)

const (
	msgVerifyReq  = 1001
	msgVerifyRsp  = 1002
	msgLoginReq   = 1003
	msgLoginRsp   = 1004
	msgMainReq    = 1005
	msgPingReq    = 1007
	msgPingRsp    = 1008
	msgSceneRec   = 1203
	msgArchiveGet = 1213
	msgGachaReq   = 1445
	msgGachaRec   = 1449
	msgShopInfo   = 1675
	msgShopBuy    = 1677
	msgBoxOpen    = 1745
	msgBoxPick    = 1747
	msgGather     = 1751
	msgAchieveGet = 1761
	msgMonster    = 1851
	msgPlayStatus = 1919
	msgSendAction = 1967
	msgGenericB   = 2307
	readDeadline  = 20 * time.Second
	maxFrameBytes = 2 * 1024 * 1024
	tickCapture   = 247 * time.Millisecond
	tickPing      = 5160 * time.Millisecond
	tickStatus    = 2970 * time.Millisecond
)

// benchConfig 保存一次压测的全部参数 导出字段便于写入结构化报告
//
// benchConfig holds every parameter of one benchmark run and exports fields for structured reports
type benchConfig struct {
	Addr        string        `json:"addr"`
	Gate        string        `json:"gate"`
	Password    string        `json:"password"`
	Prefix      string        `json:"prefix"`
	Profile     string        `json:"profile"`
	Count       int           `json:"concurrency"`
	Duration    time.Duration `json:"duration"`
	Interval    time.Duration `json:"tick_interval"`
	Rounds      int           `json:"rounds"`
	Reuse       bool          `json:"reuse_login"`
	Prepare     bool          `json:"prepare"`
	Timeout     time.Duration `json:"timeout"`
	Seed        uint64        `json:"seed"`
	Pair        bool          `json:"pair_mode"`
	PrepareOnly bool          `json:"prepare_only"`
	ConfigPath  string        `json:"config_path"`
}

// counters 汇总一次压测的双向计数 延迟样本与错误分类
//
// counters aggregates bidirectional counts latency samples and error categories for one run
type counters struct {
	prepareOK     atomic.Int64
	prepareErr    atomic.Int64
	httpOK        atomic.Int64
	httpErr       atomic.Int64
	verifyOK      atomic.Int64
	loginOK       atomic.Int64
	upPackets     atomic.Int64
	upBytes       atomic.Int64
	downPackets   atomic.Int64
	downBytes     atomic.Int64
	upByOpcode    sync.Map
	downByOpcode  sync.Map
	unsupported   atomic.Int64
	classAuth     atomic.Int64
	classHTTPNet  atomic.Int64
	classDial     atomic.Int64
	classVerify   atomic.Int64
	classLogin    atomic.Int64
	classTimeout  atomic.Int64
	classRead     atomic.Int64
	classEncode   atomic.Int64
	latencyMu     sync.Mutex
	verifySamples []float64
	loginSamples  []float64
	pingSamples   []float64
	statusSamples []float64
	actionSamples []float64
	shopSamples   []float64
	boxSamples    []float64
	syncSamples   []float64
	sendOffsets   []float64
	sendBlockedN  atomic.Int64
	sendBlockedMS atomic.Int64
	pairUID       atomic.Uint32
	pairLastSend  atomic.Int64
	start         time.Time
}

// errorKind 对失败做分类 便于报告定位瓶颈位置
//
// errorKind classifies failures so reports can locate the bottleneck
type errorKind int

const (
	errNone errorKind = iota
	errAuth
	errHTTPNet
	errDial
	errVerify
	errLogin
	errTimeout
	errRead
	errEncode
	errUnsupported
)

// observeOpcode 按请求编号把一次往返延迟写入对应样本集合
//
// observeOpcode routes one round trip latency into the sample set of its request opcode
func (c *counters) observeOpcode(id uint32, d time.Duration) {
	c.latencyMu.Lock()
	defer c.latencyMu.Unlock()
	v := float64(d.Nanoseconds()) / 1e6
	switch id {
	case msgPingReq:
		c.pingSamples = append(c.pingSamples, v)
	case msgPlayStatus:
		c.statusSamples = append(c.statusSamples, v)
	case msgSendAction:
		c.actionSamples = append(c.actionSamples, v)
	case msgShopInfo:
		c.shopSamples = append(c.shopSamples, v)
	case msgBoxOpen:
		c.boxSamples = append(c.boxSamples, v)
	}
}

// addOpcode 累加某个 opcode 的计数与字节数
//
// addOpcode adds the count and byte total of one opcode
func (c *counters) addOpcode(m *sync.Map, id uint32, bytes int) {
	v, _ := m.LoadOrStore(id, &opcodeStat{})
	v.(*opcodeStat).count.Add(1)
	v.(*opcodeStat).bytes.Add(int64(bytes))
}

// recordError 按分类累加一次失败
//
// recordError adds one failure to its category
func (c *counters) recordError(kind errorKind) {
	switch kind {
	case errAuth:
		c.classAuth.Add(1)
	case errHTTPNet:
		c.classHTTPNet.Add(1)
	case errDial:
		c.classDial.Add(1)
	case errVerify:
		c.classVerify.Add(1)
	case errLogin:
		c.classLogin.Add(1)
	case errTimeout:
		c.classTimeout.Add(1)
	case errRead:
		c.classRead.Add(1)
	case errEncode:
		c.classEncode.Add(1)
	case errUnsupported:
		c.unsupported.Add(1)
	}
}

// observe 记录一次成功操作的延迟 分位数只统计成功样本
//
// observe records one successful latency sample and quantiles use successful samples only
func (c *counters) observe(kind errorKind, d time.Duration) {
	c.latencyMu.Lock()
	defer c.latencyMu.Unlock()
	v := float64(d.Nanoseconds()) / 1e6
	switch kind {
	case errVerify:
		c.verifySamples = append(c.verifySamples, v)
	case errLogin:
		c.loginSamples = append(c.loginSamples, v)
	case errNone:
		c.pingSamples = append(c.pingSamples, v)
	}
}

// opcodeStat 保存单个 opcode 的上下行包数与字节数
//
// opcodeStat holds the packet count and byte total of a single opcode
type opcodeStat struct {
	count atomic.Int64
	bytes atomic.Int64
}

// latencyStats 输出样本数与 p50 p95 p99 三个分位数
//
// latencyStats emits sample count and the p50 p95 p99 quantiles
type latencyStats struct {
	Count int     `json:"count"`
	P50   float64 `json:"p50_ms"`
	P95   float64 `json:"p95_ms"`
	P99   float64 `json:"p99_ms"`
}

// percentile 返回升序样本在给定分位处的值 空样本返回零
//
// percentile returns the value at the given quantile of ascending samples and zero for empty input
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// makeLatencyStats 复制样本后排序 避免影响采集期间的追加写入
//
// makeLatencyStats copies and sorts samples so concurrent appends cannot affect it
func makeLatencyStats(samples []float64) latencyStats {
	cp := append([]float64(nil), samples...)
	sort.Float64s(cp)
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	return latencyStats{
		Count: len(cp),
		P50:   round(percentile(cp, 0.50)),
		P95:   round(percentile(cp, 0.95)),
		P99:   round(percentile(cp, 0.99)),
	}
}

// report 是一次压测输出的结构化统计根对象
//
// report is the structured statistics root emitted by one benchmark run
type report struct {
	Config        benchConfig        `json:"config"`
	DurationMS    int64              `json:"duration_ms"`
	Prepare       resultPair         `json:"prepare"`
	HTTPLogin     resultPair         `json:"http_login"`
	Verify        resultPair         `json:"verify"`
	PlayerLogin   resultPair         `json:"player_login"`
	Heartbeat     resultPair         `json:"heartbeat"`
	Errors        map[string]int64   `json:"errors"`
	Throughput    throughputStats    `json:"throughput"`
	Bidirectional bidirectionalStats `json:"bidirectional"`
	Latency       latencyReport      `json:"latency_ms"`
	SelfResource  selfResource       `json:"self_resource"`
	Diagnostic    diagnosticStats    `json:"diagnostic"`
}

// diagnosticStats 保存验证请求相对运行起点的发送偏移分位数
//
// diagnosticStats holds quantiles of verify send offsets relative to run start
type diagnosticStats struct {
	VerifySendOffset latencyStats `json:"verify_send_offset_ms"`
}

// resultPair 记录某阶段成功与失败次数
//
// resultPair records the success and failure counts of one phase
type resultPair struct {
	OK   int64 `json:"ok"`
	Fail int64 `json:"fail"`
}

// throughputStats 给出登录每秒与总包每秒
//
// throughputStats gives logins per second and total packets per second
type throughputStats struct {
	LoginPerSec  float64 `json:"login_per_sec"`
	PacketPerSec float64 `json:"packet_per_sec"`
}

// bidirectionalStats 给出上下行包速率 字节速率 每玩家下行速率与按 opcode 的计数矩阵
//
// bidirectionalStats gives up/down packet and byte rates, per-player downlink rates, and opcode count matrices
type bidirectionalStats struct {
	UpPacketsPerSec      float64              `json:"up_packets_per_sec"`
	DownPacketsPerSec    float64              `json:"down_packets_per_sec"`
	UpBytesPerSec        float64              `json:"up_bytes_per_sec"`
	DownBytesPerSec      float64              `json:"down_bytes_per_sec"`
	DownPacketsPerPlayer float64              `json:"down_packets_per_player_sec"`
	DownBytesPerPlayer   float64              `json:"down_bytes_per_player_sec"`
	UpOpcodes            map[string]opcodeOut `json:"up_opcodes"`
	DownOpcodes          map[string]opcodeOut `json:"down_opcodes"`
	UnsupportedResponses int64                `json:"unsupported_response"`
	SendBlockedCount     int64                `json:"send_blocked_count"`
	SendBlockedMS        int64                `json:"send_blocked_ms"`
}

// opcodeOut 是单个 opcode 的输出结构
//
// opcodeOut is the output shape of a single opcode
type opcodeOut struct {
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"`
}

// latencyReport 汇总验证 玩家登录 心跳 状态推送与表情五个阶段的延迟
//
// latencyReport summarizes verification player login heartbeat status push and action latency
type latencyReport struct {
	Verify    latencyStats `json:"verify"`
	PlayerLog latencyStats `json:"player_login"`
	Heartbeat latencyStats `json:"heartbeat"`
	Status    latencyStats `json:"play_status"`
	Action    latencyStats `json:"send_action"`
	Shop      latencyStats `json:"shop_info"`
	Box       latencyStats `json:"treasure_box"`
	Sync      latencyStats `json:"movement_visibility"`
}

// selfResource 给出压测进程自身资源占用
//
// selfResource reports the benchmark process own resource usage
type selfResource struct {
	Goroutines   int     `json:"goroutines"`
	HeapAllocMB  float64 `json:"heap_alloc_mb"`
	TotalAllocMB float64 `json:"total_alloc_mb"`
	GCCount      uint32  `json:"gc_count"`
}

// behavior 描述一个上行行为的权重与采样函数
//
// behavior describes the weight and sampler of one outbound behavior
type behavior struct {
	id      uint32
	name    string
	weight  float64
	payload func(cl *client, rng *rand.Rand) map[string]any
	respond bool
	kind    errorKind
}

// behaviorTable 返回按预设权重采样的行为集合
//
// behaviorTable returns the behavior set sampled by preset weights
func behaviorTable() []behavior {
	return []behavior{
		{msgSceneRec, "PlayerSceneRecordReq", 83.70, sceneRecordBody, false, errNone},
		{msgPingReq, "PlayerPingReq", 4.30, pingBody, true, errNone},
		{msgPlayStatus, "SceneInterActionPlayStatusReq", 2.70, statusBody, true, errUnsupported},
		{msgGachaRec, "GachaRecordReq", 0.86, emptyBody, true, errUnsupported},
		{msgArchiveGet, "GetArchiveInfoReq", 0.74, archiveBody, true, errUnsupported},
		{msgGenericB, "GenericSceneBReq", 0.74, emptyBody, true, errUnsupported},
		{msgAchieveGet, "GetAchieveOneGroupReq", 0.57, emptyBody, true, errUnsupported},
		{msgShopInfo, "ShopInfoReq", 0.57, emptyBody, true, errUnsupported},
		{msgGachaReq, "GachaReq", 0.57, emptyBody, true, errUnsupported},
		{msgShopBuy, "ShopBuyReq", 0.46, emptyBody, true, errUnsupported},
		{msgSendAction, "SendActionReq", 0.34, actionBody, true, errUnsupported},
		{msgBoxOpen, "TreasureBoxOpenReq", 0.17, boxOpenBody, true, errUnsupported},
		{msgBoxPick, "TreasureBoxPickReq", 0.17, boxPickBody, true, errUnsupported},
		{msgMonster, "MonsterDeadReq", 0.17, monsterBody, true, errUnsupported},
		{msgGather, "GatherReq", 0.06, gatherBody, true, errUnsupported},
	}
}

// pickBehavior 按权重随机选取一个行为
//
// pickBehavior selects one behavior by weight
func pickBehavior(rng *rand.Rand, list []behavior) behavior {
	total := 0.0
	for _, b := range list {
		total += b.weight
	}
	v := rng.Float64() * total
	for _, b := range list {
		v -= b.weight
		if v <= 0 {
			return b
		}
	}
	return list[0]
}

// vec3 表示协议中的三维坐标
//
// vec3 represents a three-dimensional coordinate in the protocol
type vec3 struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
	Z int32 `json:"z"`
}

// rot2 表示协议中的二维朝向
//
// rot2 represents a two-dimensional rotation in the protocol
type rot2 struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// client 模拟一个真实客户端 持有协议注册表 HTTP 客户端与 TCP 连接
//
// client emulates one real client holding a protocol registry, HTTP client, and TCP connection
type client struct {
	cfg       *benchConfig
	reg       *protocol.Registry
	idx       int
	user      string
	token     string
	uid       string
	conn      net.Conn
	br        *bufio.Reader
	packet    uint32
	httpCli   *http.Client
	c         *counters
	rng       *rand.Rand
	pos       vec3
	frame     int
	profile   string
	pendingMu sync.Mutex
	pending   map[uint32]chan pendingFrame
}

// frameRequest 按 OverField 帧格式编码请求
//
// frameRequest encodes one request using the OverField frame format
func (cl *client) frameRequest(msgID uint32, body map[string]any) ([]byte, error) {
	jb, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	payload, err := cl.reg.EncodeJSON(msgID, jb)
	if err != nil {
		return nil, err
	}
	cl.packet++
	head, err := cl.reg.EncodePacketHead(protocol.PacketHead{
		MsgID:    msgID,
		BodyLen:  uint32(len(payload)),
		PacketID: cl.packet,
	})
	if err != nil {
		return nil, err
	}
	frame := make([]byte, 2+len(head)+len(payload))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(head)))
	copy(frame[2:], head)
	copy(frame[2+len(head):], payload)
	return frame, nil
}

// classify 把请求错误归类为超时 读失败或其他失败
//
// classify maps a request error to timeout read failure or another category
func classify(err error) errorKind {
	if err == nil {
		return errNone
	}
	if strings.Contains(err.Error(), "deadline exceeded") || strings.Contains(err.Error(), "Client.Timeout") {
		return errTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errTimeout
	}
	if err == io.EOF || strings.Contains(err.Error(), "read") || strings.Contains(err.Error(), "EOF") || strings.Contains(err.Error(), "reset") {
		return errRead
	}
	return errVerify
}

// pendingFrame 是读协程交给等待方的一帧响应
//
// pendingFrame is one response frame handed from the reader to a waiter
type pendingFrame struct {
	msgID  uint32
	body   map[string]any
	err    error
	readAt time.Time
}

// sendAndWait 在写包前登记等待通道 避免高负载下服务端先回包而读协程找不到等待方
//
// sendAndWait registers the waiter before writing so a fast server reply cannot be dropped under load
func (cl *client) sendAndWait(msgID, want uint32, body map[string]any, timeout time.Duration) (map[string]any, time.Duration, uint32, error) {
	ch := make(chan pendingFrame, 1)
	frame, err := cl.frameRequest(msgID, body)
	if err != nil {
		cl.c.recordError(errEncode)
		return nil, 0, 0, err
	}
	packetID := cl.packet
	cl.pendingMu.Lock()
	cl.pending[packetID] = ch
	cl.pendingMu.Unlock()
	defer func() {
		cl.pendingMu.Lock()
		delete(cl.pending, packetID)
		cl.pendingMu.Unlock()
	}()
	sentAt := time.Now()
	if _, err := cl.conn.Write(frame); err != nil {
		return nil, 0, 0, err
	}
	cl.c.upPackets.Add(1)
	cl.c.upBytes.Add(int64(len(frame)))
	cl.c.addOpcode(&cl.c.upByOpcode, msgID, len(frame))
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case f := <-ch:
		if f.err != nil {
			return nil, 0, 0, f.err
		}
		if f.msgID != want {
			return nil, 0, 0, fmt.Errorf("unexpected msg %d want %d", f.msgID, want)
		}
		return f.body, f.readAt.Sub(sentAt), packetID, nil
	case <-timer.C:
		return nil, 0, 0, fmt.Errorf("response timeout for msg %d", want)
	}
}

// sendRequest 发送一个请求并计入上行统计
//
// sendRequest sends one request and accounts for its outbound bytes
func (cl *client) sendRequest(msgID uint32, body map[string]any) (uint32, error) {
	frame, err := cl.frameRequest(msgID, body)
	if err != nil {
		cl.c.recordError(errEncode)
		return 0, err
	}
	t0 := time.Now()
	_, err = cl.conn.Write(frame)
	elapsed := time.Since(t0)
	if elapsed > 10*time.Millisecond {
		cl.c.sendBlockedN.Add(1)
		cl.c.sendBlockedMS.Add(int64(elapsed.Milliseconds()))
	}
	if err != nil {
		return 0, err
	}
	cl.c.upPackets.Add(1)
	cl.c.upBytes.Add(int64(len(frame)))
	cl.c.addOpcode(&cl.c.upByOpcode, msgID, len(frame))
	return cl.packet, nil
}

// sendTracked 登记等待通道后发送 但不等待响应 由读协程按 PacketID 记录 RTT
//
// sendTracked registers a waiter and sends without blocking, leaving RTT recording to the reader
func (cl *client) sendTracked(msgID, want uint32, body map[string]any) error {
	frame, err := cl.frameRequest(msgID, body)
	if err != nil {
		cl.c.recordError(errEncode)
		return err
	}
	packetID := cl.packet
	ch := make(chan pendingFrame, 1)
	cl.pendingMu.Lock()
	cl.pending[packetID] = ch
	cl.pendingMu.Unlock()
	sentAt := time.Now()
	if _, err := cl.conn.Write(frame); err != nil {
		cl.pendingMu.Lock()
		delete(cl.pending, packetID)
		cl.pendingMu.Unlock()
		return err
	}
	cl.c.upPackets.Add(1)
	cl.c.upBytes.Add(int64(len(frame)))
	cl.c.addOpcode(&cl.c.upByOpcode, msgID, len(frame))
	go func() {
		timer := time.NewTimer(readDeadline)
		defer timer.Stop()
		select {
		case f := <-ch:
			if f.err == nil && f.msgID == want {
				cl.c.observeOpcode(msgID, f.readAt.Sub(sentAt))
			} else {
				cl.c.recordError(errUnsupported)
			}
		case <-timer.C:
			cl.pendingMu.Lock()
			delete(cl.pending, packetID)
			cl.pendingMu.Unlock()
			cl.c.recordError(errUnsupported)
		}
	}()
	return nil
}

// handshake 完成 HTTP 取令牌与 TCP 1001 1003 登录
//
// handshake completes HTTP token issue and the TCP 1001 and 1003 login steps
func (cl *client) handshake(stop <-chan struct{}) error {
	data, err := cl.httpRequest("/api/login", map[string]any{"email": cl.user, "password": cl.cfg.Password})
	if err != nil {
		cl.c.httpErr.Add(1)
		cl.c.recordError(classify(err))
		return err
	}
	var out struct {
		Success    bool   `json:"success"`
		Msg        string `json:"msg"`
		SuccessURL string `json:"successUrl"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf("login rejected: %s", out.Msg)
	}
	u, err := url.Parse(out.SuccessURL)
	if err != nil {
		return err
	}
	cl.token = u.Query().Get("userToken")
	cl.uid = u.Query().Get("uid")
	if cl.token == "" || cl.uid == "" {
		return fmt.Errorf("login response missing credentials")
	}
	cl.c.httpOK.Add(1)

	conn, err := net.DialTimeout("tcp", cl.cfg.Gate, cl.cfg.Timeout)
	if err != nil {
		cl.c.recordError(errDial)
		return err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	cl.conn = conn
	cl.br = bufio.NewReaderSize(conn, 64*1024)
	cl.pending = make(map[uint32]chan pendingFrame)
	go cl.readLoop(stop)

	device := fmt.Sprintf("ofbench-device-%d", cl.idx)
	cl.c.latencyMu.Lock()
	cl.c.sendOffsets = append(cl.c.sendOffsets, float64(time.Since(cl.c.start).Microseconds())/1000.0)
	cl.c.latencyMu.Unlock()
	_, d, _, err := cl.sendAndWait(msgVerifyReq, msgVerifyRsp, map[string]any{
		"account_type": 16666,
		"device_uuid":  device,
		"login_token":  cl.token,
		"sdkUid":       cl.uid,
	}, readDeadline)
	if err != nil {
		cl.c.recordError(classify(err))
		return err
	}
	cl.c.verifyOK.Add(1)
	cl.c.observe(errVerify, d)

	_, d, _, err = cl.sendAndWait(msgLoginReq, msgLoginRsp, map[string]any{
		"client_version": "2026-10-24-12-00-58",
		"device_uuid":    device,
	}, readDeadline)
	if err != nil {
		cl.c.recordError(errLogin)
		return err
	}
	cl.c.loginOK.Add(1)
	cl.c.observe(errLogin, d)
	// 1005 触发服务端加入频道 只有加入后 1203 才会广播给同频道其他玩家
	//
	// 1005 makes the server join the channel, which is required before 1203 can broadcast to peers
	if _, err := cl.sendRequest(msgMainReq, map[string]any{}); err != nil {
		return err
	}
	softWait(stop, 200*time.Millisecond)
	return nil
}

// httpRequest 向 HTTP Dispatch 发起一次 JSON 请求
//
// httpRequest sends one JSON request to the HTTP Dispatch
func (cl *client) httpRequest(path string, body any) ([]byte, error) {
	return httpRequestRaw(cl.httpCli, cl.cfg.Addr+path, body)
}

// newHTTPClient 构造高连接池压测专用 HTTP 客户端
// 默认每主机两 idle 连接会让数百并发登录排队重建连接 干扰服务端容量结论
//
// newHTTPClient builds an HTTP client with a larger connection pool for benchmarking
// The default two idle connections per host makes hundreds of concurrent logins queue for new connections and skews capacity results
func newHTTPClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 512
	tr.MaxIdleConnsPerHost = 256
	tr.MaxConnsPerHost = 512
	tr.IdleConnTimeout = 90 * time.Second
	return &http.Client{Transport: tr, Timeout: timeout}
}

// httpRequestRaw 发起一次 POST JSON 请求并返回响应体
//
// httpRequestRaw performs one POST JSON request and returns the response body
func httpRequestRaw(cli *http.Client, target string, body any) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %d: %s", resp.StatusCode, string(data))
	}
	return data, nil
}

// prepareAccount 通过 /api/register 准备一个可重复使用的账号
//
// prepareAccount provisions one reusable account through /api/register
func prepareAccount(cfg *benchConfig, cli *http.Client, user string) error {
	raw, err := httpRequestRaw(cli, cfg.Addr+"/api/register", map[string]any{
		"username": user,
		"password": cfg.Password,
	})
	if err != nil {
		return err
	}
	var out struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	if !out.Success && !strings.Contains(out.Msg, "already exists") {
		return fmt.Errorf("register rejected: %s", out.Msg)
	}
	return nil
}

// emptyBody 返回空请求体
//
// emptyBody returns an empty request body
func emptyBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{}
}

// pingBody 返回心跳请求体
//
// pingBody returns the heartbeat request body
func pingBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"client_time_ms": strconv.FormatInt(time.Now().UnixMilli(), 10)}
}

// sceneRecordBody 构造标准形态的 1203 移动同步包
//
// sceneRecordBody constructs a 1203 movement sync packet in the expected protocol shape
func sceneRecordBody(cl *client, rng *rand.Rand) map[string]any {
	cl.frame++
	cl.pos.X += int32(rng.IntN(7) - 3)
	cl.pos.Z += int32(rng.IntN(7) - 3)
	moving := cl.profile == "active" && rng.IntN(10) < 7
	jump := moving && rng.IntN(12) == 0
	item := map[string]any{
		"syncType":        1,
		"pos":             map[string]any{"x": cl.pos.X, "y": 19, "z": cl.pos.Z},
		"rot":             map[string]any{"x": 35999, "y": 21923},
		"animeIsGrounded": true,
	}
	if moving {
		commands := []int{1, 3, 2, 10, 4, 6, 7, 8, 9}
		cmd := commands[rng.IntN(len(commands))]
		if jump {
			cmd = 1
		}
		item = map[string]any{
			"syncType":           2,
			"commandType":        cmd,
			"framestamp":         cl.frame * 16,
			"pos":                map[string]any{"x": cl.pos.X, "z": cl.pos.Z},
			"rot":                map[string]any{"x": 35999, "y": 21923},
			"animeVerticalSpeed": -1.0 - rng.Float64()*3,
		}
		if !jump {
			item["animeVerticalSpeed"] = -rng.Float64() * 0.5
		}
	} else if rng.IntN(2) == 0 {
		item = map[string]any{"animeIsGrounded": true, "isStatic": true, "pos": map[string]any{}, "rot": map[string]any{}, "syncType": 1}
	}
	return map[string]any{
		"data": map[string]any{
			"charRecorderDataLst": []map[string]any{{
				"charId":  101001,
				"dataLst": []map[string]any{item},
			}},
			"ping": "100",
		},
	}
}

// statusBody 构造 1919 交互状态包
//
// statusBody constructs the 1919 interaction status packet
func statusBody(cl *client, rng *rand.Rand) map[string]any {
	ids := []int{5002, 80002}
	pushes := []string{"AddKeepingStatus", "Immediately"}
	return map[string]any{
		"actionStatus": map[string]any{"id": ids[rng.IntN(2)], "value1": "2031"},
		"pushType":     pushes[rng.IntN(2)],
	}
}

// actionBody 构造 1967 表情包
//
// actionBody constructs the 1967 emote packet
func actionBody(cl *client, rng *rand.Rand) map[string]any {
	ids := []int{1010, 1011}
	return map[string]any{"actionId": ids[rng.IntN(2)]}
}

// boxOpenBody 构造 1745 宝箱开启包
//
// boxOpenBody constructs the 1745 treasure box open packet
func boxOpenBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"treasureBoxIndex": 74}
}

// boxPickBody 构造 1747 宝箱拾取包
//
// boxPickBody constructs the 1747 treasure box pickup packet
func boxPickBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"boxIndex": 74, "pickIndex": -1}
}

// gatherBody 构造 1751 采集包
//
// gatherBody constructs the 1751 gather packet
func gatherBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"gatherItem": map[string]any{"Index": 717468573, "Reward": 300000101}}
}

// monsterBody 构造 1851 怪物死亡包
//
// monsterBody constructs the 1851 monster dead packet
func monsterBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"monsterId": 1205}
}

// archiveBody 构造 1213 档案查询包
//
// archiveBody constructs the 1213 archive query packet
func archiveBody(cl *client, rng *rand.Rand) map[string]any {
	return map[string]any{"key": "example"}
}

// readLoop 持续读取所有下行帧 计数并记录 opcode 与字节数
//
// readLoop continuously reads all downlink frames, counting opcodes and bytes
func (cl *client) readLoop(stop <-chan struct{}) {
	var lb [2]byte
	for {
		select {
		case <-stop:
			return
		default:
		}
		// 每轮读取前刷新截止时间 长跑中静默连接不因固定窗口超时退出
		//
		// Refresh the read deadline before every round so a silent connection in a long run does not exit on a fixed window
		if err := cl.conn.SetReadDeadline(time.Now().Add(readDeadline)); err != nil {
			return
		}
		if _, err := io.ReadFull(cl.br, lb[:]); err != nil {
			return
		}
		hlen := int(binary.BigEndian.Uint16(lb[:]))
		if hlen == 0 || hlen > 4096 {
			return
		}
		hb := make([]byte, hlen)
		if _, err := io.ReadFull(cl.br, hb); err != nil {
			return
		}
		head, err := cl.reg.DecodePacketHead(hb)
		if err != nil {
			return
		}
		if head.BodyLen > maxFrameBytes {
			return
		}
		bb := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(cl.br, bb); err != nil {
			return
		}
		cl.c.downPackets.Add(1)
		cl.c.downBytes.Add(int64(2 + hlen + len(bb)))
		cl.c.addOpcode(&cl.c.downByOpcode, head.MsgID, 2+hlen+len(bb))

		// 配对模式下从 1206 中按 player_id 找到发送方的 recorder 帧并记录可见延迟
		//
		// In pair mode find the sender recorder frame by player_id in 1206 and record visibility latency
		if head.MsgID == 1206 && cl.cfg.Pair {
			last := cl.c.pairLastSend.Load()
			if last > 0 && cl.c.pairUID.Load() != 0 {
				name, msg, _, derr := cl.reg.DecodeBody(head.MsgID, 0, bb)
				if derr == nil && msg != nil {
					if jb, merr := protocol.MarshalJSON(msg); merr == nil {
						var notice struct {
							Data []struct {
								PlayerID uint32 `json:"player_id"`
							} `json:"data"`
						}
						if json.Unmarshal(jb, &notice) == nil {
							for _, entry := range notice.Data {
								if entry.PlayerID == cl.c.pairUID.Load() {
									cl.c.latencyMu.Lock()
									cl.c.syncSamples = append(cl.c.syncSamples, float64(time.Since(time.Unix(0, last)).Nanoseconds())/1e6)
									cl.c.latencyMu.Unlock()
									break
								}
							}
						}
					}
				}
				_ = name
			}
		}

		// 读协程是唯一读取连接的协程 按包编号把响应交给等待方
		//
		// The reader is the only goroutine reading the connection and hands responses to waiters by packet ID
		cl.pendingMu.Lock()
		ch, ok := cl.pending[head.PacketID]
		cl.pendingMu.Unlock()
		if !ok {
			continue
		}
		frame := pendingFrame{msgID: head.MsgID, readAt: time.Now()}
		plain := bb
		if head.Flag&1 == 1 {
			plain, err = snappy.Decode(nil, bb)
			if err != nil {
				frame.err = err
			}
		}
		if frame.err == nil {
			name, msg, _, derr := cl.reg.DecodeBody(head.MsgID, 0, plain)
			if derr != nil || msg == nil {
				frame.err = fmt.Errorf("decode %s: %v", name, derr)
			} else {
				jb, merr := protocol.MarshalJSON(msg)
				if merr != nil {
					frame.err = merr
				} else {
					_ = json.Unmarshal(jb, &frame.body)
				}
			}
		}
		select {
		case ch <- frame:
		default:
		}
	}
}

// softWait  behaviors whose response mapping is uncertain are counted as unsupported after a short wait
//
// softWait 对响应映射不确定的行为在短等待后记为不支持响应
func softWait(stop <-chan struct{}, d time.Duration) {
	select {
	case <-time.After(d):
	case <-stop:
	}
}

// runWorker 驱动一个虚拟玩家的完整生命周期
//
// runWorker drives the full lifecycle of one virtual player
func runWorker(cfg *benchConfig, reg *protocol.Registry, idx int, c *counters, stop <-chan struct{}, user string, httpCli *http.Client) {
	cl := &client{
		cfg:     cfg,
		reg:     reg,
		idx:     idx,
		user:    user,
		httpCli: httpCli,
		c:       c,
		rng:     rand.New(rand.NewPCG(cfg.Seed, uint64(idx)*7919+1)),
		pos:     vec3{X: 2333, Y: 19, Z: 477},
		profile: cfg.Profile,
	}
	if err := cl.handshake(stop); err != nil {
		return
	}

	tick := cfg.Interval
	if tick <= 0 {
		tick = tickCapture
	}
	// 带响应的行为由独立协程按各自节拍发送 主循环不等待任何响应
	// Response-bearing behaviors run in their own goroutine while the main loop never waits for a reply
	deadline := time.Now().Add(cfg.Duration)
	go func() {
		nextPing := time.Now().Add(tickPing)
		nextStatus := time.Now().Add(tickStatus)
		nextAction := time.Now().Add(3 * time.Second)
		for {
			select {
			case <-stop:
				return
			default:
			}
			now := time.Now()
			if now.After(deadline) {
				return
			}
			switch {
			case !now.Before(nextPing):
				_ = cl.sendTracked(msgPingReq, msgPingRsp, pingBody(cl, cl.rng))
				nextPing = now.Add(tickPing)
			case !now.Before(nextStatus):
				_ = cl.sendTracked(msgPlayStatus, 1920, statusBody(cl, cl.rng))
				nextStatus = now.Add(tickStatus)
			case !now.Before(nextAction):
				_ = cl.sendTracked(msgSendAction, 1968, actionBody(cl, cl.rng))
				nextAction = now.Add(3 * time.Second)
			default:
				select {
				case <-time.After(50 * time.Millisecond):
				case <-stop:
					return
				}
			}
		}
	}()

	for round := 0; round < cfg.Rounds; round++ {
		select {
		case <-stop:
			return
		default:
		}
		now := time.Now()
		if now.After(deadline) {
			return
		}
		// 主循环只发 1203 移动同步 严格按 247ms 节拍
		// The main loop only sends 1203 movement frames on a strict 247ms cadence
		_, err := cl.sendRequest(msgSceneRec, sceneRecordBody(cl, cl.rng))
		if err != nil {
			c.recordError(classify(err))
			return
		}
		select {
		case <-time.After(tick):
		case <-stop:
			return
		}
	}
}

// normalizeAddr 把目标地址补齐为带 http 协议的 URL
//
// normalizeAddr completes a target address into a URL with the http scheme
func normalizeAddr(raw string) string {
	if !strings.Contains(raw, "://") {
		return "http://" + raw
	}
	return raw
}

// forbiddenPorts 列出压测绝不能连接或监听的默认端口
//
// forbiddenPorts lists default ports that benchmark runs must never connect to or bind
var forbiddenPorts = []string{":18881", ":11001", ":21001", ":443", ":444"}

// checkTargetPorts 拒绝指向任何默认端口的目标地址
//
// checkTargetPorts rejects target addresses that point at any default port
func checkTargetPorts(addr, gate string) error {
	targets := []string{addr, gate}
	for _, target := range targets {
		u, err := url.Parse(target)
		if err == nil && u.Port() != "" {
			target = ":" + u.Port()
		}
		for _, port := range forbiddenPorts {
			if strings.HasSuffix(target, port) {
				return fmt.Errorf("target %q resolves to forbidden port %s", target, port)
			}
		}
	}
	return nil
}

// runPairWorker 运行双客户端配对模式 客户端零发送 1203 客户端一接收 1206 并记录移动可见延迟
//
// runPairWorker runs the paired-client mode where client zero sends 1203 and client one receives 1206 to measure movement visibility latency
func runPairWorker(cfg *benchConfig, reg *protocol.Registry, c *counters, stop <-chan struct{}, cli *http.Client, user0, user1 string) {
	cl0 := &client{cfg: cfg, reg: reg, idx: 0, user: user0, httpCli: cli, c: c, rng: rand.New(rand.NewPCG(cfg.Seed, 1)), pos: vec3{X: 2333, Y: 19, Z: 477}, profile: cfg.Profile}
	cl1 := &client{cfg: cfg, reg: reg, idx: 1, user: user1, httpCli: cli, c: c, rng: rand.New(rand.NewPCG(cfg.Seed, 2)), pos: vec3{X: 2333, Y: 19, Z: 477}, profile: cfg.Profile}
	if err := cl0.handshake(stop); err != nil {
		return
	}
	if err := cl1.handshake(stop); err != nil {
		return
	}
	c.pairUID.Store(uint64ToUint32(cl0.uid))
	tick := cfg.Interval
	if tick <= 0 {
		tick = tickCapture
	}
	deadline := time.Now().Add(cfg.Duration)
	for round := 0; round < cfg.Rounds; round++ {
		select {
		case <-stop:
			return
		default:
		}
		if time.Now().After(deadline) {
			return
		}
		body := sceneRecordBody(cl0, cl0.rng)
		c.pairLastSend.Store(time.Now().UnixNano())
		if _, err := cl0.sendRequest(msgSceneRec, body); err != nil {
			c.recordError(classify(err))
			return
		}
		select {
		case <-time.After(tick):
		case <-stop:
			return
		}
	}
}

// uint64ToUint32 把登录响应里的字符串玩家编号转成 uint32
//
// uint64ToUint32 converts the string player ID from the login response into uint32
func uint64ToUint32(raw string) uint32 {
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0
	}
	return uint32(v)
}

// loadRegistry 从指定容器加载网络协议注册表，容器缺失或损坏时返回错误
//
// loadRegistry loads the network protocol registry from the given container, returning an error when it is missing or corrupt
func loadRegistry(tablesPath string) (*protocol.Registry, error) {
	data, err := protocoldata.LoadFrom(tablesPath)
	if err != nil {
		return nil, err
	}
	return protocol.LoadRegistryBytes(data.NetDescriptors())
}

// buildOpcodeMap 把 sync.Map 中的统计导出为 JSON 映射
//
// buildOpcodeMap exports statistics in a sync.Map into a JSON map
func buildOpcodeMap(m *sync.Map) map[string]opcodeOut {
	out := make(map[string]opcodeOut)
	m.Range(func(k, v any) bool {
		id := k.(uint32)
		s := v.(*opcodeStat)
		out[strconv.FormatUint(uint64(id), 10)] = opcodeOut{Count: s.count.Load(), Bytes: s.bytes.Load()}
		return true
	})
	return out
}

// buildReport 根据计数与采集窗口生成最终结构化报告
//
// buildReport generates the final structured report from counters and the observation window
func buildReport(cfg *benchConfig, c *counters, elapsed time.Duration) report {
	c.latencyMu.Lock()
	defer c.latencyMu.Unlock()
	secs := elapsed.Seconds()
	if secs <= 0 {
		secs = 1
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	logins := c.verifyOK.Load() + c.loginOK.Load()
	packets := c.upPackets.Load() + c.downPackets.Load()
	round := func(v float64) float64 { return math.Round(v*100) / 100 }
	return report{
		Config:      *cfg,
		DurationMS:  elapsed.Milliseconds(),
		Prepare:     resultPair{OK: c.prepareOK.Load(), Fail: c.prepareErr.Load()},
		HTTPLogin:   resultPair{OK: c.httpOK.Load(), Fail: c.httpErr.Load()},
		Verify:      resultPair{OK: c.verifyOK.Load(), Fail: c.classVerify.Load() + c.classTimeout.Load() + c.classRead.Load()},
		PlayerLogin: resultPair{OK: c.loginOK.Load(), Fail: c.classLogin.Load()},
		Heartbeat:   resultPair{OK: int64(len(c.pingSamples)), Fail: c.pingErrForReport()},
		Errors: map[string]int64{
			"http_auth": c.classAuth.Load(),
			"http_net":  c.classHTTPNet.Load(),
			"tcp_dial":  c.classDial.Load(),
			"verify":    c.classVerify.Load(),
			"login":     c.classLogin.Load(),
			"timeout":   c.classTimeout.Load(),
			"read":      c.classRead.Load(),
			"encode":    c.classEncode.Load(),
		},
		Throughput: throughputStats{
			LoginPerSec:  round(float64(logins) / secs),
			PacketPerSec: round(float64(packets) / secs),
		},
		Bidirectional: bidirectionalStats{
			UpPacketsPerSec:      round(float64(c.upPackets.Load()) / secs),
			DownPacketsPerSec:    round(float64(c.downPackets.Load()) / secs),
			UpBytesPerSec:        round(float64(c.upBytes.Load()) / secs),
			DownBytesPerSec:      round(float64(c.downBytes.Load()) / secs),
			DownPacketsPerPlayer: round(float64(c.downPackets.Load()) / secs / float64(cfg.Count)),
			DownBytesPerPlayer:   round(float64(c.downBytes.Load()) / secs / float64(cfg.Count)),
			UpOpcodes:            buildOpcodeMap(&c.upByOpcode),
			DownOpcodes:          buildOpcodeMap(&c.downByOpcode),
			UnsupportedResponses: c.unsupported.Load(),
			SendBlockedCount:     c.sendBlockedN.Load(),
			SendBlockedMS:        c.sendBlockedMS.Load(),
		},
		Latency: latencyReport{
			Verify:    makeLatencyStats(c.verifySamples),
			PlayerLog: makeLatencyStats(c.loginSamples),
			Heartbeat: makeLatencyStats(c.pingSamples),
			Status:    makeLatencyStats(c.statusSamples),
			Action:    makeLatencyStats(c.actionSamples),
			Shop:      makeLatencyStats(c.shopSamples),
			Box:       makeLatencyStats(c.boxSamples),
			Sync:      makeLatencyStats(c.syncSamples),
		},
		SelfResource: selfResource{
			Goroutines:   runtime.NumGoroutine(),
			HeapAllocMB:  round(float64(mem.HeapAlloc) / (1 << 20)),
			TotalAllocMB: round(float64(mem.TotalAlloc) / (1 << 20)),
			GCCount:      mem.NumGC,
		},
		Diagnostic: diagnosticStats{
			VerifySendOffset: makeLatencyStats(c.sendOffsets),
		},
	}
}

// pingErrForReport 心跳失败次数由读错误与超时共同构成
//
// pingErrForReport derives heartbeat failures from read errors and timeouts
func (c *counters) pingErrForReport() int64 {
	return c.classRead.Load() + c.classTimeout.Load()
}

func main() {
	cfg := &benchConfig{}
	var outPath string
	var tablesPath string
	flag.StringVar(&outPath, "out", "", "Write the JSON report to this file, default is stdout")
	flag.StringVar(&cfg.Addr, "addr", "", "HTTP Dispatch base URL, must be provided explicitly")
	flag.StringVar(&cfg.Gate, "gate", "", "Game TCP gateway address, must be provided explicitly")
	flag.StringVar(&cfg.Prefix, "prefix", "bench", "Account username prefix ending with an index")
	flag.StringVar(&cfg.Password, "password", "", "Password for benchmark accounts, must be provided explicitly")
	flag.StringVar(&cfg.Profile, "profile", "capture", "Behavior profile: capture or active")
	flag.IntVar(&cfg.Count, "c", 10, "Number of concurrent connections")
	flag.DurationVar(&cfg.Duration, "duration", 30*time.Second, "Observation duration")
	flag.DurationVar(&cfg.Interval, "interval", 0, "Behavior tick override, default 247ms from capture")
	flag.IntVar(&cfg.Rounds, "rounds", 1<<30, "Maximum behavior rounds per connection")
	flag.BoolVar(&cfg.Reuse, "reuse", true, "Reuse one TCP login across behavior rounds")
	flag.BoolVar(&cfg.Prepare, "prepare", true, "Prepare accounts via HTTP /api/register before the run")
	flag.BoolVar(&cfg.PrepareOnly, "prepare-only", false, "Prepare accounts and exit without running the load")
	flag.DurationVar(&cfg.Timeout, "timeout", 10*time.Second, "HTTP and TCP dial timeout")
	flag.Uint64Var(&cfg.Seed, "seed", 20261205, "Random seed for reproducible behavior sampling")
	flag.BoolVar(&cfg.Pair, "pair", false, "Run two paired clients to measure 1203 to 1206 movement visibility latency")
	flag.StringVar(&cfg.ConfigPath, "config", "", "Path to the benchmark server config, required to prove which ports are in use")
	flag.StringVar(&tablesPath, "tables", "", "Path to the protocol data container, required to decode messages")
	flag.Parse()

	if cfg.Count <= 0 || (cfg.Duration <= 0 && !cfg.PrepareOnly) {
		log.Fatal("-c and -duration must be positive")
	}
	if tablesPath == "" {
		log.Fatal("-tables is required; the benchmark tool ships no protocol data")
	}
	if cfg.ConfigPath == "" {
		log.Fatal("-config is required; benchmark runs must never fall back to default ports 18881/11001/21001/443/444")
	}
	if cfg.Password == "" {
		log.Fatal("-password is required; benchmark credentials must be provided explicitly")
	}
	if cfg.Addr == "" || cfg.Gate == "" {
		log.Fatal("-addr and -gate are required; benchmark endpoints must be provided explicitly")
	}
	if cfg.Profile != "capture" && cfg.Profile != "active" {
		log.Fatal("-profile must be capture or active")
	}
	reg, err := loadRegistry(tablesPath)
	if err != nil {
		log.Fatalf("load protocol registry: %v", err)
	}
	cfg.Addr = normalizeAddr(strings.TrimSuffix(cfg.Addr, "/"))
	if err := checkTargetPorts(cfg.Addr, cfg.Gate); err != nil {
		log.Fatalf("target port check failed: %v", err)
	}

	c := &counters{start: time.Now()}
	cli := newHTTPClient(cfg.Timeout)
	for i := 0; i < cfg.Count; i++ {
		user := fmt.Sprintf("%s%04d@example.com", cfg.Prefix, i)
		if err := prepareAccount(cfg, cli, user); err != nil {
			c.prepareErr.Add(1)
			log.Fatalf("prepare %s: %v", user, err)
		}
		c.prepareOK.Add(1)
	}
	if cfg.PrepareOnly {
		log.Printf("ofbench prepared %d accounts", c.prepareOK.Load())
		return
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	begin := time.Now()
	if cfg.Pair {
		u0 := fmt.Sprintf("%s0000@example.com", cfg.Prefix)
		u1 := fmt.Sprintf("%s0001@example.com", cfg.Prefix)
		for _, user := range []string{u0, u1} {
			if err := prepareAccount(cfg, cli, user); err != nil {
				c.prepareErr.Add(1)
				log.Fatalf("prepare %s: %v", user, err)
			}
			c.prepareOK.Add(1)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			runPairWorker(cfg, reg, c, stop, cli, u0, u1)
		}()
	} else {
		for i := 0; i < cfg.Count; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				user := fmt.Sprintf("%s%04d@example.com", cfg.Prefix, i)
				runWorker(cfg, reg, idx, c, stop, user, cli)
			}(i)
		}
	}
	waitDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(waitDone)
	}()
	select {
	case <-time.After(cfg.Duration):
	case <-waitDone:
	}
	close(stop)
	<-waitDone

	rep := buildReport(cfg, c, time.Since(begin))
	log.Printf("BENCHSUMMARY config=%s addr=%s gate=%s profile=%s concurrency=%d seed=%d", cfg.ConfigPath, cfg.Addr, cfg.Gate, cfg.Profile, cfg.Count, cfg.Seed)
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		log.Fatalf("marshal report: %v", err)
	}
	if outPath != "" {
		if err := os.WriteFile(outPath, append(data, '\n'), 0o644); err != nil {
			log.Fatalf("write report: %v", err)
		}
		log.Printf("ofbench report written to %s", outPath)
		return
	}
	fmt.Println(string(data))
}
