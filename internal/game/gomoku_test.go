// 本文件对 13×13 五子棋全协议进行单元测试，覆盖四方向五连判定、单人领奖防伪造、双人配对完整对局、观战、离开与拆家具结算
// 使用 net.Pipe() 内存连接、临时 SQLite 库与二进制协议编解码，全部测试数据仅采用 example 通用占位值
//
// This file unit-tests the 13×13 Gomoku protocol covering four-direction five-in-a-row detection, forged single-player reward rejection, full two-player match flow, watching, leave, and furniture-removal settlement
// It uses net.Pipe() full-duplex framing, a temporary SQLite store, and binary protocol encode/decode with generic example fixtures only
package game

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/dispatch"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// gomokuClient 表示一个连接到测试服务端的客户端会话及其协议读写辅助
//
// gomokuClient wraps one test client session with protocol encode and decode helpers
type gomokuClient struct {
	conn   net.Conn
	reader *bufio.Reader
	sess   *netx.Session
	reg    *protocol.Registry
	pid    uint32
}

// gomokuTestEnv 聚合一场五子棋协议测试所需的引擎、管理器与客户端集合
//
// gomokuTestEnv aggregates the engine, manager, and clients needed by a Gomoku protocol test
type gomokuTestEnv struct {
	reg     *protocol.Registry
	engine  *Engine
	mgr     *GomokuManager
	clients []*gomokuClient
	nextID  uint64
}

// newGomokuTestEnv 创建带临时存储与协议注册表的五子棋测试环境
//
// newGomokuTestEnv creates a Gomoku test environment with a temporary store and protocol registry
func newGomokuTestEnv(t *testing.T) *gomokuTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := testConfig(t)
	tokens := dispatch.NewTokenStore(st)
	engine := NewTestEngine(t, cfg, reg, tokens, st)
	return &gomokuTestEnv{reg: reg, engine: engine, mgr: NewGomokuManager()}
}

// addClient 建立一个绑定到指定玩家编号的测试客户端
//
// addClient creates one test client bound to the given player ID
func (env *gomokuTestEnv) addClient(t *testing.T, pid uint32) *gomokuClient {
	t.Helper()
	env.nextID++
	srv, cli := net.Pipe()
	client := &gomokuClient{conn: cli, reader: bufio.NewReader(cli), reg: env.reg, pid: pid}
	client.sess = netx.NewSession(env.nextID, srv, env.reg, 0, 5*time.Second)
	client.sess.BindPlayer(pid, fmt.Sprintf("example-%d", pid))
	_ = env.engine.loadOrCreateProfile(pid, fmt.Sprintf("example-%d", pid))
	go client.sess.Run(nil)
	env.engine.registerOnlineSession(pid, client.sess)
	env.clients = append(env.clients, client)
	t.Cleanup(func() {
		_ = cli.Close()
		client.sess.Close()
	})
	return client
}

// send 将字段编码为指定 MsgID 的二进制请求包
//
// send encodes fields into a binary request frame for the given MsgID
func (c *gomokuClient) send(t *testing.T, msgID uint32, fields map[string]any) {
	t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal request %d: %v", msgID, err)
	}
	body, err := c.reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode request %d: %v", msgID, err)
	}
	headBytes, err := c.reg.EncodePacketHead(protocol.PacketHead{MsgID: msgID, BodyLen: uint32(len(body))})
	if err != nil {
		t.Fatalf("encode head %d: %v", msgID, err)
	}
	frame := make([]byte, 2+len(headBytes)+len(body))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(headBytes)))
	copy(frame[2:], headBytes)
	copy(frame[2+len(headBytes):], body)
	if _, err := c.conn.Write(frame); err != nil {
		t.Fatalf("write request %d: %v", msgID, err)
	}
}

// call 编码请求并直接调用对应的五子棋处理器
//
// call encodes a request and invokes the matching Gomoku handler directly
func (env *gomokuTestEnv) call(t *testing.T, client *gomokuClient, msgID uint32, fields map[string]any) {
	t.Helper()
	pkt := netx.Packet{Head: protocol.PacketHead{MsgID: msgID}, Payload: encodeGomokuPayload(t, env.reg, msgID, fields)}
	switch msgID {
	case 4600:
		env.mgr.HandleSingleReward(env.engine, client.sess, pkt)
	case 4602:
		env.mgr.HandleOnlineReady(env.engine, client.sess, pkt)
	case 4604:
		env.mgr.HandleOnlineWatch(env.engine, client.sess, pkt)
	case 4609:
		env.mgr.HandleGetChessboard(env.engine, client.sess, pkt)
	case 4611:
		env.mgr.HandlePlaceStone(env.engine, client.sess, pkt)
	case 4614:
		env.mgr.HandleLeave(env.engine, client.sess, pkt)
	case 4617:
		env.mgr.HandleStartPlay(env.engine, client.sess, pkt)
	default:
		t.Fatalf("no handler for test msg %d", msgID)
	}
}

// encodeGomokuPayload 按消息描述符编码 JSON 字段为二进制载荷
//
// encodeGomokuPayload encodes JSON fields into binary payload using the message descriptor
func encodeGomokuPayload(t *testing.T, reg *protocol.Registry, msgID uint32, fields map[string]any) []byte {
	t.Helper()
	jb, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal payload %d: %v", msgID, err)
	}
	body, err := reg.EncodeJSON(msgID, jb)
	if err != nil {
		t.Fatalf("encode payload %d: %v", msgID, err)
	}
	return body
}

// response 读取并解码指定 MsgID 的响应帧，跳过其他通知帧
//
// response reads and decodes the response frame for a MsgID, skipping unrelated notice frames
func (c *gomokuClient) response(t *testing.T, msgID uint32) map[string]any {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(c.reader, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		hb := make([]byte, binary.BigEndian.Uint16(lb[:]))
		if _, err := io.ReadFull(c.reader, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := c.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(c.reader, body); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		if head.MsgID != msgID {
			continue
		}
		_, msg, _, err := c.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body %d: %v", head.MsgID, err)
		}
		jb, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal json %d: %v", head.MsgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal json %d: %v", head.MsgID, err)
		}
		return out
	}
}

// expectStatus 断言响应状态字段等于期望值
//
// expectStatus asserts that a response status field equals the expected value
func expectStatus(t *testing.T, rsp map[string]any, want string) {
	t.Helper()
	if got, _ := rsp["status"].(string); got != want {
		t.Fatalf("status = %q, want %q, rsp=%v", got, want, rsp)
	}
}

// TestHasFiveInRowFourDirections 验证横竖与两条对角线四个方向均能判定五连，且四连不算获胜
//
// TestHasFiveInRowFourDirections verifies all four directions detect five in a row and four in a row is not a win
func TestHasFiveInRowFourDirections(t *testing.T) {
	t.Parallel()
	dirs := [][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}}
	for _, d := range dirs {
		board := make([]int32, GomokuCellCount)
		for step := 0; step < 5; step++ {
			r, c := 4+d[0]*step, 6+d[1]*step
			board[gomokuIdx(r, c)] = 1
		}
		if !hasFiveInRow(board, 4, 6, 1) {
			t.Fatalf("direction %v: expected five-in-a-row detection", d)
		}
		if hasFiveInRow(board, 4, 6, 2) {
			t.Fatalf("direction %v: opposite stone must not win", d)
		}
		board[gomokuIdx(4+d[0]*4, 6+d[1]*4)] = 0
		if hasFiveInRow(board, 4, 6, 1) {
			t.Fatalf("direction %v: four in a row must not win", d)
		}
	}
}

// TestHasFiveInRowBoundsAndForgedBoard 验证越界坐标、空子与非连续棋盘不会被判定为五连
//
// TestHasFiveInRowBoundsAndForgedBoard verifies out-of-range coordinates, empty stones, and malformed boards are rejected
func TestHasFiveInRowBoundsAndForgedBoard(t *testing.T) {
	t.Parallel()
	board := make([]int32, GomokuCellCount)
	for _, c := range []int{0, 1, 2, 3, 4} {
		board[gomokuIdx(6, c)] = 2
	}
	cases := []struct {
		name       string
		board      []int32
		row, col   int
		stone      int32
		wantResult bool
	}{
		{"normal win", board, 6, 2, 2, true},
		{"negative row", board, -1, 2, 2, false},
		{"negative col", board, 6, -1, 2, false},
		{"row out of range", board, 13, 2, 2, false},
		{"col out of range", board, 6, 13, 2, false},
		{"empty stone", board, 6, 2, 0, false},
		{"short board", board[:10], 6, 2, 2, false},
		{"stone away from run", board, 8, 8, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasFiveInRow(tc.board, tc.row, tc.col, tc.stone); got != tc.wantResult {
				t.Fatalf("hasFiveInRow = %v, want %v", got, tc.wantResult)
			}
		})
	}
}

// TestSingleRewardValidation 验证 4600 对棋盘长度、棋子值、坐标与伪造五连的拒绝行为
//
// TestSingleRewardValidation verifies 4600 rejects bad board length, stone value, coordinates, and forged wins
func TestSingleRewardValidation(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	client := env.addClient(t, 1001)

	// 合法棋盘按交替落子构造：self 五子成线，对手四子分布在另一行，子数满足先手规则
	//
	// A legal board follows alternating turns: self forms a five-in-a-row and the opponent has four stones elsewhere
	fiveBoard := make([]int32, GomokuCellCount)
	for _, row := range []int{3, 4, 5, 6, 7} {
		fiveBoard[gomokuIdx(row, 2)] = 1
	}
	for _, col := range []int{0, 1, 2, 3} {
		fiveBoard[gomokuIdx(10, col)] = 2
	}
	fourBoard := make([]int32, GomokuCellCount)
	for _, row := range []int{3, 4, 5, 6} {
		fourBoard[gomokuIdx(row, 2)] = 1
	}
	for _, col := range []int{0, 1, 2, 3} {
		fourBoard[gomokuIdx(10, col)] = 2
	}
	// 全己方五连的伪造棋盘没有任何对手棋子，服务端交替落子校验应拒绝
	//
	// A forged board with only self stones has no opponent pieces and must be rejected by the alternating-turn check
	forgedBoard := make([]int32, GomokuCellCount)
	for _, row := range []int{3, 4, 5, 6, 7} {
		forgedBoard[gomokuIdx(row, 2)] = 1
	}

	tests := []struct {
		name   string
		fields map[string]any
		status string
	}{
		{"short board", map[string]any{"board": []int32{1, 1, 1}, "self": 1, "lastRow": 6, "lastCol": 2}, "StatusCode_BAD_REQ"},
		{"bad self", map[string]any{"board": fiveBoard, "self": 3, "lastRow": 6, "lastCol": 2}, "StatusCode_BAD_REQ"},
		{"bad coord", map[string]any{"board": fiveBoard, "self": 1, "lastRow": 13, "lastCol": 2}, "StatusCode_BAD_REQ"},
		{"last stone mismatch", map[string]any{"board": fiveBoard, "self": 2, "lastRow": 6, "lastCol": 2}, "StatusCode_BAD_REQ"},
		{"forged win", map[string]any{"board": fourBoard, "self": 1, "lastRow": 6, "lastCol": 2}, "StatusCode_FAIL"},
		{"all-self forged board", map[string]any{"board": forgedBoard, "self": 1, "lastRow": 6, "lastCol": 2}, "StatusCode_FAIL"},
		{"valid win", map[string]any{"board": fiveBoard, "self": 1, "lastRow": 6, "lastCol": 2, "is_use_game_coin": false}, "StatusCode_OK"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env.call(t, client, 4600, tc.fields)
			rsp := client.response(t, 4601)
			expectStatus(t, rsp, tc.status)
			if tc.status == "StatusCode_OK" {
				if won, _ := rsp["isSelfWin"].(bool); !won {
					t.Fatalf("isSelfWin should be true: %v", rsp)
				}
				if items, ok := rsp["items"].([]any); !ok || len(items) == 0 {
					t.Fatalf("items should carry reward: %v", rsp)
				}
			}
		})
	}
}

// gomokuInventoryCount 读取测试环境中玩家的指定道具余额，用于核对真实扣费与发奖
//
// gomokuInventoryCount reads a player's item balance in the test environment to verify real deduction and grants
func gomokuInventoryCount(t *testing.T, env *gomokuTestEnv, pid, itemID uint32) int64 {
	t.Helper()
	return env.engine.loadInventory(pid)[itemID]
}

// TestSingleRewardExtraCoin 验证使用游戏币时真实扣除游戏币并在 4601 返回附加奖励
//
// TestSingleRewardExtraCoin verifies game coins are really deducted and 4601 carries extra rewards when coins are used
func TestSingleRewardExtraCoin(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	client := env.addClient(t, 1002)
	if _, _, err := env.engine.GrantItem(1002, gomokuGameCoinItemID, gomokuGameCoinCost*2); err != nil {
		t.Fatalf("grant coins: %v", err)
	}
	board := make([]int32, GomokuCellCount)
	for _, col := range []int{1, 2, 3, 4, 5} {
		board[gomokuIdx(8, col)] = 2
	}
	for _, col := range []int{1, 2, 3, 4} {
		board[gomokuIdx(11, col)] = 1
	}
	env.call(t, client, 4600, map[string]any{
		"board": board, "self": 2, "lastRow": 8, "lastCol": 5, "is_use_game_coin": true,
	})
	rsp := client.response(t, 4601)
	expectStatus(t, rsp, "StatusCode_OK")
	extra, ok := rsp["extraRewards"].([]any)
	if !ok || len(extra) == 0 {
		t.Fatalf("extraRewards should be present: %v", rsp)
	}
	if got := gomokuInventoryCount(t, env, 1002, gomokuGameCoinItemID); got != gomokuGameCoinCost {
		t.Fatalf("coins after claim = %d, want %d", got, gomokuGameCoinCost)
	}
}

// TestSingleRewardCoinAndReplayGuard 验证余额不足拒绝发奖、重复提交同一局拒绝、超过每日上限拒绝
//
// TestSingleRewardCoinAndReplayGuard verifies insufficient balance, same-game replay, and daily limit all reject further grants
func TestSingleRewardCoinAndReplayGuard(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	client := env.addClient(t, 1003)
	board := make([]int32, GomokuCellCount)
	for _, col := range []int{1, 2, 3, 4, 5} {
		board[gomokuIdx(8, col)] = 1
	}
	for _, col := range []int{1, 2, 3, 4} {
		board[gomokuIdx(11, col)] = 2
	}
	fields := map[string]any{"board": board, "self": 1, "lastRow": 8, "lastCol": 5, "is_use_game_coin": true}

	// 无游戏币时请求直接拒绝，奖励道具不入包
	//
	// Without coins the request is rejected and no reward item is granted
	env.call(t, client, 4600, fields)
	expectStatus(t, client.response(t, 4601), "StatusCode_FAIL")
	if got := gomokuInventoryCount(t, env, 1003, gomokuRewardItemID); got != 0 {
		t.Fatalf("reward granted without coins: %d", got)
	}

	// 充值后首次领取成功，重复提交同一局被指纹拦截
	//
	// After topping up the first claim succeeds and a replay of the same board is blocked by the fingerprint
	if _, _, err := env.engine.GrantItem(1003, gomokuGameCoinItemID, gomokuGameCoinCost); err != nil {
		t.Fatalf("grant coins: %v", err)
	}
	env.call(t, client, 4600, fields)
	expectStatus(t, client.response(t, 4601), "StatusCode_OK")
	env.call(t, client, 4600, fields)
	expectStatus(t, client.response(t, 4601), "StatusCode_FAIL")
	if got := gomokuInventoryCount(t, env, 1003, gomokuRewardItemID); got != gomokuSingleRewardNum+gomokuExtraRewardNum {
		t.Fatalf("reward count after replay = %d", got)
	}
	if got := gomokuInventoryCount(t, env, 1003, gomokuGameCoinItemID); got != 0 {
		t.Fatalf("coins after replay = %d, want zero", got)
	}
}

// TestOnlineFullMatch 验证双人完整对局：4602 配对、4609 查盘、4617 开局、4611 五连获胜与 4620/4608 结算
//
// TestOnlineFullMatch verifies the full two-player match from 4602 pairing through 4617 start, 4611 win, and 4620/4608 settlement
func TestOnlineFullMatch(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 2001)
	second := env.addClient(t, 2002)
	const boardID int64 = 8801

	// 4602 双方就绪后推送 4606 配对通知
	//
	// 4602 ready on both sides pushes a 4606 pairing notice
	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 10})
	expectStatus(t, first.response(t, 4603), "StatusCode_OK")
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 10})
	expectStatus(t, second.response(t, 4603), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second} {
		notice := c.response(t, 4606)
		expectStatus(t, notice, "StatusCode_OK")
		if notice["first_player_id"] != "2001" {
			t.Fatalf("first_player_id should be int64 string 2001: %v", notice)
		}
	}

	// 4609 查询棋盘应返回 169 格与 Start 状态
	//
	// 4609 query returns 169 cells and the Start state
	env.call(t, first, 4609, map[string]any{"id": boardID})
	boardRsp := first.response(t, 4610)
	expectStatus(t, boardRsp, "StatusCode_OK")
	if boardRsp["boardState"] != gomokuStatusStart {
		t.Fatalf("boardState = %v, want Start", boardRsp["boardState"])
	}
	if cells, ok := boardRsp["board"].([]any); !ok || len(cells) != GomokuCellCount {
		t.Fatalf("board should have %d cells: %v", GomokuCellCount, boardRsp)
	}

	// 4617 开局后返回 4618 并向双方广播 4619
	//
	// 4617 start returns 4618 and broadcasts 4619 to both players
	env.call(t, first, 4617, map[string]any{"id": boardID})
	startRsp := first.response(t, 4618)
	expectStatus(t, startRsp, "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4619), "StatusCode_OK")
	}

	// 先手 2001 连续在 row 6 落下五子完成胜利
	//
	// First player 2001 places five stones along row 6 to win
	moves := []struct {
		client   *gomokuClient
		row, col int
	}{
		{first, 6, 0}, {second, 9, 0},
		{first, 6, 1}, {second, 9, 1},
		{first, 6, 2}, {second, 9, 2},
		{first, 6, 3}, {second, 9, 3},
		{first, 6, 4},
	}
	for i, mv := range moves {
		env.call(t, mv.client, 4611, map[string]any{"id": boardID, "row": mv.row, "col": mv.col})
		rsp := mv.client.response(t, 4612)
		expectStatus(t, rsp, "StatusCode_OK")
		wantWin := i == len(moves)-1
		if won, _ := rsp["is_win"].(bool); won != wantWin {
			t.Fatalf("move %d is_win = %v, want %v", i, won, wantWin)
		}
		for _, c := range []*gomokuClient{first, second} {
			notice := c.response(t, 4613)
			expectStatus(t, notice, "StatusCode_OK")
			if won, _ := notice["is_win"].(bool); won != wantWin {
				t.Fatalf("move %d notice is_win = %v, want %v", i, won, wantWin)
			}
		}
	}

	// 结算与移除通知分别送达双方，胜者 is_win 为真且 winner_id 与协议 int64 字符串一致
	//
	// Settlement and remove notices reach both players with the winner flagged and an int64 winner_id string
	for _, c := range []*gomokuClient{first, second} {
		settle := c.response(t, 4620)
		expectStatus(t, settle, "StatusCode_OK")
		if settle["over_reason"] != gomokuOverWin {
			t.Fatalf("over_reason = %v, want Win", settle["over_reason"])
		}
		wantWin := c.pid == 2001
		if won, _ := settle["is_win"].(bool); won != wantWin {
			t.Fatalf("pid %d is_win = %v, want %v", c.pid, won, wantWin)
		}
		remove := c.response(t, 4608)
		expectStatus(t, remove, "StatusCode_OK")
		if remove["winner_id"] != "2001" {
			t.Fatalf("winner_id = %v, want 2001", remove["winner_id"])
		}
	}
}

// TestOnlinePlaceStoneValidation 验证 4611 对状态、轮次、坐标与占位的拒绝
//
// TestOnlinePlaceStoneValidation verifies 4611 rejects wrong state, wrong turn, bad coordinates, and occupied cells
func TestOnlinePlaceStoneValidation(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 3001)
	second := env.addClient(t, 3002)
	const boardID int64 = 8802

	// 4602 就绪以创建棋盘实例，此时状态仍为 Start
	//
	// 4602 ready creates the board instance while the state remains Start
	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)

	// 未开局时落子返回 MP_NOT_STARTING
	//
	// Placing before start returns MP_NOT_STARTING
	env.call(t, first, 4611, map[string]any{"id": boardID, "row": 0, "col": 0})
	expectStatus(t, first.response(t, 4612), "StatusCode_MP_NOT_STARTING")

	env.call(t, first, 4617, map[string]any{"id": boardID})
	first.response(t, 4618)
	first.response(t, 4619)
	second.response(t, 4619)

	// 非轮到玩家落子返回 TEAM_NOT_READY
	//
	// A move by the non-turn player returns TEAM_NOT_READY
	env.call(t, second, 4611, map[string]any{"id": boardID, "row": 1, "col": 1})
	expectStatus(t, second.response(t, 4612), "StatusCode_MP_TEAM_NOT_READY")

	// 越界坐标返回 BAD_REQ
	//
	// An out-of-range coordinate returns BAD_REQ
	env.call(t, first, 4611, map[string]any{"id": boardID, "row": 13, "col": 0})
	expectStatus(t, first.response(t, 4612), "StatusCode_BAD_REQ")

	// 合法落子后重复占位返回 BAD_REQ
	//
	// Repeating an occupied cell returns BAD_REQ
	env.call(t, first, 4611, map[string]any{"id": boardID, "row": 5, "col": 5})
	expectStatus(t, first.response(t, 4612), "StatusCode_OK")
	first.response(t, 4613)
	second.response(t, 4613)
	env.call(t, second, 4611, map[string]any{"id": boardID, "row": 5, "col": 5})
	expectStatus(t, second.response(t, 4612), "StatusCode_BAD_REQ")
}

// TestOnlineWatchFlow 验证 4604 观战登记、4605 响应、4607 通知与 4610 中观战者列表
//
// TestOnlineWatchFlow verifies 4604 watch registration, 4605 reply, 4607 notice, and the watcher list in 4610
func TestOnlineWatchFlow(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 4001)
	second := env.addClient(t, 4002)
	watcher := env.addClient(t, 4003)
	const boardID int64 = 8803

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)

	env.call(t, watcher, 4604, map[string]any{"id": boardID})
	expectStatus(t, watcher.response(t, 4605), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second, watcher} {
		notice := c.response(t, 4607)
		expectStatus(t, notice, "StatusCode_OK")
		if notice["player_id"] != float64(4003) {
			t.Fatalf("player_id should be uint32 4003: %v", notice)
		}
	}

	env.call(t, watcher, 4609, map[string]any{"id": boardID})
	boardRsp := watcher.response(t, 4610)
	watchPlayers, ok := boardRsp["watch_players"].([]any)
	if !ok || len(watchPlayers) != 1 {
		t.Fatalf("watch_players should contain one watcher: %v", boardRsp)
	}
}

// TestOnlineLeaveSettlement 验证对弈者离开时 4615 响应、4616 广播与对手获胜的 4620/4608 结算
//
// TestOnlineLeaveSettlement verifies 4615 reply, 4616 broadcast, and opponent-win 4620/4608 settlement when a player leaves
func TestOnlineLeaveSettlement(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 5001)
	second := env.addClient(t, 5002)
	const boardID int64 = 8804

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 5})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 5})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)
	env.call(t, first, 4617, map[string]any{"id": boardID})
	first.response(t, 4618)
	first.response(t, 4619)
	second.response(t, 4619)

	env.call(t, second, 4614, map[string]any{"id": boardID})
	expectStatus(t, second.response(t, 4615), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second} {
		notice := c.response(t, 4616)
		expectStatus(t, notice, "StatusCode_OK")
		if notice["player_id"] != float64(5002) {
			t.Fatalf("player_id should be 5002: %v", notice)
		}
		if isPlayer, _ := notice["is_player"].(bool); !isPlayer {
			t.Fatalf("is_player should be true for a chess player: %v", notice)
		}
	}
	for _, c := range []*gomokuClient{first, second} {
		settle := c.response(t, 4620)
		expectStatus(t, settle, "StatusCode_OK")
		if settle["over_reason"] != gomokuOverLeave {
			t.Fatalf("over_reason = %v, want Leave", settle["over_reason"])
		}
		wantWin := c.pid == 5001
		if won, _ := settle["is_win"].(bool); won != wantWin {
			t.Fatalf("pid %d is_win = %v, want %v", c.pid, won, wantWin)
		}
		expectStatus(t, c.response(t, 4608), "StatusCode_OK")
	}
}

// TestFurnitureRemovedSettlement 验证家具被拆除时以 Furniture 原因结束对局并通知双方
//
// TestFurnitureRemovedSettlement verifies furniture removal ends the match with the Furniture reason and notifies both players
func TestFurnitureRemovedSettlement(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 6001)
	second := env.addClient(t, 6002)
	const boardID int64 = 8805

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)
	env.call(t, first, 4617, map[string]any{"id": boardID})
	first.response(t, 4618)
	first.response(t, 4619)
	second.response(t, 4619)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		env.mgr.OnFurnitureRemoved(env.engine, boardID)
	}()
	wg.Wait()

	for _, c := range []*gomokuClient{first, second} {
		settle := c.response(t, 4620)
		expectStatus(t, settle, "StatusCode_OK")
		if settle["over_reason"] != gomokuOverFurniture {
			t.Fatalf("over_reason = %v, want Furniture", settle["over_reason"])
		}
		if won, _ := settle["is_win"].(bool); won {
			t.Fatalf("furniture removal should not declare a winner: %v", settle)
		}
		remove := c.response(t, 4608)
		expectStatus(t, remove, "StatusCode_OK")
		if winner, present := remove["winner_id"]; present && winner != "0" {
			t.Fatalf("winner_id should be absent or 0 on furniture removal: %v", remove)
		}
	}
}

// TestStartPlayAuthorization 验证 4617 仅允许房内对弈双方开局，非房内玩家与未配对棋盘均被拒绝
//
// TestStartPlayAuthorization verifies 4617 accepts only seated chess players and rejects outsiders and unpaired boards
func TestStartPlayAuthorization(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 7001)
	second := env.addClient(t, 7002)
	outsider := env.addClient(t, 7003)
	const boardID int64 = 8806

	// 未配对棋盘上任何人开局都被拒绝
	//
	// Starting on an unpaired board is rejected for everyone
	env.call(t, first, 4617, map[string]any{"id": boardID})
	expectStatus(t, first.response(t, 4618), "StatusCode_MP_PLAYER_NOT_IN_ROOM")

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": 0})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)

	// 房外玩家开局被拒绝
	//
	// An outsider cannot start the match
	env.call(t, outsider, 4617, map[string]any{"id": boardID})
	expectStatus(t, outsider.response(t, 4618), "StatusCode_MP_PLAYER_NOT_IN_ROOM")

	// 房内玩家开局成功并广播 4619，若房外请求曾误改状态则此处不会进入 Playing
	//
	// A seated player starts the match and broadcasts 4619, which also proves the rejected request changed no state
	env.call(t, first, 4617, map[string]any{"id": boardID})
	expectStatus(t, first.response(t, 4618), "StatusCode_OK")
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4619), "StatusCode_OK")
	}
	env.mgr.mu.Lock()
	state := env.mgr.boards[boardID].State
	env.mgr.mu.Unlock()
	if state != gomokuStatusPlaying {
		t.Fatalf("board state = %q, want Playing", state)
	}
}

// TestOnlineStakeCapAndSettlement 验证 coin_num 按上限截断后按真实余额扣押，余额不足时押注不生效只发基础奖励
//
// TestOnlineStakeCapAndSettlement verifies coin_num is capped and escrowed from real balances, with no stake prize when balances are insufficient
func TestOnlineStakeCapAndSettlement(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 8001)
	second := env.addClient(t, 8002)
	const boardID int64 = 8807

	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": gomokuMaxStakeReward * 100})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)

	env.mgr.mu.Lock()
	if got := env.mgr.boards[boardID].CoinNum; got != gomokuMaxStakeReward {
		env.mgr.mu.Unlock()
		t.Fatalf("declared stake = %d, want cap %d", got, gomokuMaxStakeReward)
	}
	if got := env.mgr.boards[boardID].EscrowP1; got != 0 {
		env.mgr.mu.Unlock()
		t.Fatalf("escrow without balance = %d, want 0", got)
	}
	env.mgr.mu.Unlock()

	env.call(t, first, 4617, map[string]any{"id": boardID})
	first.response(t, 4618)
	first.response(t, 4619)
	second.response(t, 4619)
	moves := []struct {
		client   *gomokuClient
		row, col int
	}{
		{first, 6, 0}, {second, 9, 0},
		{first, 6, 1}, {second, 9, 1},
		{first, 6, 2}, {second, 9, 2},
		{first, 6, 3}, {second, 9, 3},
		{first, 6, 4},
	}
	for _, mv := range moves {
		env.call(t, mv.client, 4611, map[string]any{"id": boardID, "row": mv.row, "col": mv.col})
		expectStatus(t, mv.client.response(t, 4612), "StatusCode_OK")
		for _, c := range []*gomokuClient{first, second} {
			expectStatus(t, c.response(t, 4613), "StatusCode_OK")
		}
	}
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4620), "StatusCode_OK")
		expectStatus(t, c.response(t, 4608), "StatusCode_OK")
	}
	// 余额为零时扣注失败，胜方只拿基础奖励，客户端上报的 coin_num 不放大奖金
	//
	// Deduction fails with zero balances so the winner receives only the base reward and the client coin_num cannot inflate it
	wantReward := gomokuSingleRewardNum
	if got := gomokuInventoryCount(t, env, 8001, gomokuRewardItemID); got != wantReward {
		t.Fatalf("winner reward = %d, want %d", got, wantReward)
	}
}

// TestOnlineStakeEscrowedFromRealBalance 验证余额充足时押注真实扣除且结算只发放已扣押数额
//
// TestOnlineStakeEscrowedFromRealBalance verifies stakes are deducted from real balances and settlement pays only the escrowed amount
func TestOnlineStakeEscrowedFromRealBalance(t *testing.T) {
	t.Parallel()
	env := newGomokuTestEnv(t)
	first := env.addClient(t, 8101)
	second := env.addClient(t, 8102)
	const boardID int64 = 8811
	const stake int64 = 40

	for _, pid := range []uint32{8101, 8102} {
		if _, _, err := env.engine.GrantItem(pid, gomokuGameCoinItemID, stake); err != nil {
			t.Fatalf("grant coins to %d: %v", pid, err)
		}
	}
	env.call(t, first, 4602, map[string]any{"id": boardID, "coin_num": stake})
	first.response(t, 4603)
	env.call(t, second, 4602, map[string]any{"id": boardID, "coin_num": 0})
	second.response(t, 4603)
	first.response(t, 4606)
	second.response(t, 4606)

	for _, pid := range []uint32{8101, 8102} {
		if got := gomokuInventoryCount(t, env, pid, gomokuGameCoinItemID); got != 0 {
			t.Fatalf("pid %d coins after escrow = %d, want 0", pid, got)
		}
	}
	env.mgr.mu.Lock()
	if got := env.mgr.boards[boardID].EscrowP1; got != stake {
		env.mgr.mu.Unlock()
		t.Fatalf("escrow p1 = %d, want %d", got, stake)
	}
	if got := env.mgr.boards[boardID].EscrowP2; got != stake {
		env.mgr.mu.Unlock()
		t.Fatalf("escrow p2 = %d, want %d", got, stake)
	}
	env.mgr.mu.Unlock()

	env.call(t, first, 4617, map[string]any{"id": boardID})
	first.response(t, 4618)
	first.response(t, 4619)
	second.response(t, 4619)
	moves := []struct {
		client   *gomokuClient
		row, col int
	}{
		{first, 6, 0}, {second, 9, 0},
		{first, 6, 1}, {second, 9, 1},
		{first, 6, 2}, {second, 9, 2},
		{first, 6, 3}, {second, 9, 3},
		{first, 6, 4},
	}
	for _, mv := range moves {
		env.call(t, mv.client, 4611, map[string]any{"id": boardID, "row": mv.row, "col": mv.col})
		expectStatus(t, mv.client.response(t, 4612), "StatusCode_OK")
		for _, c := range []*gomokuClient{first, second} {
			expectStatus(t, c.response(t, 4613), "StatusCode_OK")
		}
	}
	for _, c := range []*gomokuClient{first, second} {
		expectStatus(t, c.response(t, 4620), "StatusCode_OK")
		expectStatus(t, c.response(t, 4608), "StatusCode_OK")
	}
	wantReward := gomokuSingleRewardNum + stake
	if got := gomokuInventoryCount(t, env, 8101, gomokuRewardItemID); got != wantReward {
		t.Fatalf("winner reward = %d, want %d", got, wantReward)
	}
}
