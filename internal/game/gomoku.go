// 本文件实现 13×13 在线与单人五子棋全协议引擎：服务端独立判定五连、防伪造领奖、双人配对开局、落子广播与结算清理
// 单人奖励由客户端本地判胜后发起 4600，服务端重算五连防止伪造，联机对局由服务端维护棋盘状态与回合
// 棋盘以家具实例 ID 为键管理，拆除家具或玩家离开时按对应原因结束对局并通知参与双方
// 单人领奖按自然日在 player_kv 中记录已领次数与上次落子，重复请求与余额不足均拒绝发放
// 联机押注在双方配对时按真实余额扣押并落库，结算只发放已扣押的数额，不采信客户端上报的奖金数额
//
// This file implements the 13×13 single-player and online Gomoku protocol engine with server-side five-in-a-row verification, forged-reward rejection, two-player pairing, stone placement broadcast, and settlement cleanup
// Single-player rewards arrive as 4600 after the client detects a win locally, so the server recomputes the line independently before granting items
// Online boards are keyed by furniture instance ID and are settled when the furniture is removed or a player leaves
// Single-player claims are tracked per calendar day in player_kv with a last-move marker so replays and insufficient balances are rejected
// Online stakes are deducted from real balances and persisted when both players pair, and settlement pays only the recorded escrow instead of trusting a client-supplied prize amount
package game

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"openfield/internal/netx"
)

const (
	// GomokuBoardSize 为棋盘边长，棋盘按该边长构造一维数组并校验行列坐标
	//
	// GomokuBoardSize is the board side length used to build the flattened board and validate row and column coordinates
	GomokuBoardSize = 13

	// GomokuCellCount 为一维棋盘格子总数，棋盘数组按该长度分配并作为落子坐标的容量上限
	//
	// GomokuCellCount is the total cell count of the flattened board, used as the array capacity and the coordinate bound for placements
	GomokuCellCount = 169

	// GomokuTurnSeconds 为每手思考时限，开局与每次落子后刷新该倒计时
	//
	// GomokuTurnSeconds is the per-move think time refreshed at start and after each placement
	GomokuTurnSeconds = 30

	// gomokuRewardItemID 为五子棋奖励使用的通用道具编号
	//
	// gomokuRewardItemID is the generic item ID used for Gomoku rewards
	gomokuRewardItemID uint32 = 101

	// gomokuGameCoinItemID 为五子棋押注使用的游戏币道具编号
	//
	// gomokuGameCoinItemID is the game coin item ID used for Gomoku stakes
	gomokuGameCoinItemID uint32 = 102

	// gomokuGameCoinCost 为使用游戏币兑换附加奖励时实际扣除的数量
	//
	// gomokuGameCoinCost is the amount deducted when exchanging coins for the extra reward
	gomokuGameCoinCost int64 = 100

	// gomokuExtraRewardNum 为扣除游戏币后额外奖励的发放数量
	//
	// gomokuExtraRewardNum is the extra reward amount granted after deducting game coins
	gomokuExtraRewardNum int64 = 300

	// gomokuSingleRewardNum 为单人五连奖励的基础发放数量
	//
	// gomokuSingleRewardNum is the base reward amount for a verified single-player win
	gomokuSingleRewardNum int64 = 200

	// gomokuDailyClaimLimit 为单人领奖每个自然日的上限
	//
	// gomokuDailyClaimLimit caps single-player claims for one player per calendar day
	gomokuDailyClaimLimit = 3

	// gomokuMaxStakeReward 为联机对局押注计入奖金的上限，防止客户端传入超大 coin_num
	//
	// gomokuMaxStakeReward caps the stake portion of online prizes to reject oversized client coin_num values
	gomokuMaxStakeReward uint32 = 1000

	// gomokuSingleNamespace 为单人领奖账本在 player_kv 中的命名空间
	//
	// gomokuSingleNamespace is the player_kv namespace for the single-player claim ledger
	gomokuSingleNamespace = "gomoku_single"
)

// 棋盘状态与结束原因的取值与 EGomokuChessBoardStatus / EGomokuOverReason 枚举一致
//
// Board states and over reasons mirror the EGomokuChessBoardStatus and EGomokuOverReason enum values
const (
	gomokuStatusNone    = "EGomokuChessBoardStatus_None"
	gomokuStatusStart   = "EGomokuChessBoardStatus_Start"
	gomokuStatusPlaying = "EGomokuChessBoardStatus_Playing"
	gomokuStatusOver    = "EGomokuChessBoardStatus_Over"

	gomokuOverNone      = "EGomokuOverReason_None"
	gomokuOverWin       = "EGomokuOverReason_Win"
	gomokuOverLeave     = "EGomokuOverReason_Leave"
	gomokuOverFurniture = "EGomokuOverReason_Furniture"
	gomokuOverTimeout   = "EGomokuOverReason_Timeout"
)

// gomokuIdx 将行列坐标映射为一维棋盘下标 idx = row*13 + col
//
// gomokuIdx maps a row and column pair to the flattened board index idx = row*13 + col
func gomokuIdx(row, col int) int {
	return row*GomokuBoardSize + col
}

// gomokuValid 判断行列坐标是否落在 13×13 棋盘内部
//
// gomokuValid reports whether a row and column pair lies inside the 13×13 board
func gomokuValid(row, col int) bool {
	return row >= 0 && row < GomokuBoardSize && col >= 0 && col < GomokuBoardSize
}

// hasFiveInRow 从落子点沿横竖与两条对角线共四个方向正反累计同色连子，任意方向达到五子即返回 true
//
// hasFiveInRow counts same-stone runs outward from the placed stone along four directions and reports true when any run reaches five
func hasFiveInRow(board []int32, row, col int, stone int32) bool {
	if !gomokuValid(row, col) || stone == 0 || len(board) < GomokuCellCount {
		return false
	}
	dirs := [4][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}}
	for _, d := range dirs {
		count := 1
		for sign := -1; sign <= 1; sign += 2 {
			for step := 1; step < 5; step++ {
				r := row + sign*d[0]*step
				c := col + sign*d[1]*step
				if !gomokuValid(r, c) || board[gomokuIdx(r, c)] != stone {
					break
				}
				count++
			}
		}
		if count >= 5 {
			return true
		}
	}
	return false
}

// gomokuBoard 保存单个棋盘家具实例的完整对局状态，棋盘使用一维数组并按 row*13+col 索引
//
// gomokuBoard holds the full match state of one board furniture instance with a flattened array indexed by row*13+col
type gomokuBoard struct {
	ID           int64
	State        string
	Player1      uint32
	Player2      uint32
	FirstPlayer  uint32
	NextPlayer   uint32
	TurnDeadline int64
	Board        [GomokuCellCount]int32
	Watchers     map[uint32]bool
	CoinNum      uint32
	// EscrowP1 与 EscrowP2 是双方在配对时真实扣除并落库的押注额，结算只按该记录发放
	// EscrowP1 and EscrowP2 are the stakes actually deducted and persisted at pairing time, and settlement pays only from this record
	EscrowP1   int64
	EscrowP2   int64
	EscrowDone bool
	Winner     uint32
	OverReason string
}

// chessOf 返回玩家在棋盘上的棋子值 1 或 2，非对弈者返回 0
//
// chessOf returns the stone value 1 or 2 for a player and zero for non-participants
func (b *gomokuBoard) chessOf(pid uint32) int32 {
	if pid != 0 && pid == b.Player1 {
		return 1
	}
	if pid != 0 && pid == b.Player2 {
		return 2
	}
	return 0
}

// opponentOf 返回对手的玩家编号，非对弈者返回 0
//
// opponentOf returns the opponent player ID and zero when the player is not in the match
func (b *gomokuBoard) opponentOf(pid uint32) uint32 {
	if pid == b.Player1 {
		return b.Player2
	}
	if pid == b.Player2 {
		return b.Player1
	}
	return 0
}

// reset 清空棋盘与对局状态，保留家具编号以便下一局复用
//
// reset clears the board and match state while keeping the furniture ID for the next round
func (b *gomokuBoard) reset() {
	b.State = gomokuStatusNone
	b.Player1 = 0
	b.Player2 = 0
	b.FirstPlayer = 0
	b.NextPlayer = 0
	b.TurnDeadline = 0
	b.Board = [GomokuCellCount]int32{}
	b.Watchers = make(map[uint32]bool)
	b.CoinNum = 0
	b.EscrowP1 = 0
	b.EscrowP2 = 0
	b.EscrowDone = false
	b.Winner = 0
	b.OverReason = gomokuOverNone
}

// GomokuManager 以互斥锁保护棋盘家具实例表，所有协议处理器共享同一状态视图
//
// GomokuManager guards the board furniture instance table with a mutex so all protocol handlers share one state view
type GomokuManager struct {
	mu     sync.Mutex
	boards map[int64]*gomokuBoard
}

// NewGomokuManager 创建空的五子棋棋盘管理器
//
// NewGomokuManager creates an empty Gomoku board manager
func NewGomokuManager() *GomokuManager {
	return &GomokuManager{boards: make(map[int64]*gomokuBoard)}
}

// boardOrCreate 取得棋盘实例，不存在时按家具编号新建
//
// boardOrCreate returns the board instance, creating one for the furniture ID when absent
func (m *GomokuManager) boardOrCreate(boardID int64) *gomokuBoard {
	if b := m.boards[boardID]; b != nil {
		return b
	}
	b := &gomokuBoard{ID: boardID, State: gomokuStatusNone, Watchers: make(map[uint32]bool)}
	m.boards[boardID] = b
	return b
}

// participants 列成对弈双方与观战者的玩家编号，双方排在前且顺序固定
//
// participants lists both chess players and watchers with the chess players first in a stable order
func (b *gomokuBoard) participants() []uint32 {
	ids := make([]uint32, 0, 2+len(b.Watchers))
	if b.Player1 != 0 {
		ids = append(ids, b.Player1)
	}
	if b.Player2 != 0 && b.Player2 != b.Player1 {
		ids = append(ids, b.Player2)
	}
	for pid := range b.Watchers {
		ids = append(ids, pid)
	}
	return ids
}

// briefInfo 构造 PlayerBriefInfo 所需的最小字段集，昵称使用通用占位
//
// briefInfo builds the minimal PlayerBriefInfo fields, using a generic placeholder nickname
func briefInfo(pid uint32) map[string]any {
	name := "example"
	return map[string]any{
		"playerId": pid,
		"nickName": name,
		"isOnline": true,
	}
}

// deadlineAfter 返回从当前时间起指定秒数后的毫秒时间戳
//
// deadlineAfter returns the millisecond timestamp a number of seconds from now
func deadlineAfter(seconds int) int64 {
	return time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli()
}

// gomokuToday 返回玩家当前自然日的日期键，领奖账本按该键隔离每日次数
//
// gomokuToday returns the player's calendar-day key used to isolate daily claim counts in the ledger
func gomokuToday() string {
	return time.Now().Format("2006-01-02")
}

// gomokuClaimLedger 保存单个玩家当日已领次数与上一次有效五连的最后落子标记
//
// gomokuClaimLedger holds the number of claims made today and the last-move marker of the last valid win for one player
type gomokuClaimLedger struct {
	Day       string
	Count     int
	LastBoard string
	LastRow   int
	LastCol   int
}

// gomokuLoadLedger 从 player_kv 读取单人领奖账本，日期不匹配时按新的一天返回空账本
//
// gomokuLoadLedger reads the single-player claim ledger from player_kv and returns an empty one when the day differs
func gomokuLoadLedger(e *Engine, pid uint32) gomokuClaimLedger {
	today := gomokuToday()
	ledger := gomokuClaimLedger{Day: today}
	if e == nil || e.store == nil || pid == 0 {
		return ledger
	}
	raw := commerceLoad(e, pid, gomokuSingleNamespace, "ledger")
	if raw != "" {
		parts := strings.Split(raw, "|")
		if len(parts) == 5 && parts[0] == today {
			ledger.Count, _ = strconv.Atoi(parts[1])
			ledger.LastBoard = parts[2]
			ledger.LastRow, _ = strconv.Atoi(parts[3])
			ledger.LastCol, _ = strconv.Atoi(parts[4])
		}
	}
	return ledger
}

// gomokuSaveLedger 将单人领奖账本写回 player_kv，供下一次请求校验每日次数与重复落子
//
// gomokuSaveLedger writes the single-player claim ledger back to player_kv for the next daily-count and replay check
func gomokuSaveLedger(e *Engine, pid uint32, ledger gomokuClaimLedger) {
	if e == nil || e.store == nil || pid == 0 {
		return
	}
	value := strings.Join([]string{
		ledger.Day,
		strconv.Itoa(ledger.Count),
		ledger.LastBoard,
		strconv.Itoa(ledger.LastRow),
		strconv.Itoa(ledger.LastCol),
	}, "|")
	commerceSave(e, pid, gomokuSingleNamespace, "ledger", value)
}

// broadcastGomoku 向给定的玩家列表发送同一条通知，在线者才会实际收到
//
// broadcastGomoku sends the same notice to the listed player IDs that are currently online
func (e *Engine) broadcastGomoku(participants []uint32, msgID uint32, notice map[string]any) {
	for _, pid := range participants {
		if sess, ok := e.getOnlineSession(pid); ok && sess != nil {
			_ = sess.SendJSON(msgID, 0, notice)
		}
	}
}

// HandleSingleReward 处理 4600 单人领奖请求并在五连复核通过后回发 4601 奖励
// 服务端按自然日记录领奖次数并要求本次落子与上次不同，使用游戏币时先真实扣除再发放附加奖励
//
// HandleSingleReward handles the 4600 single-player reward request and replies with 4601 rewards after verifying a five-in-a-row
// The server records one claim ledger per calendar day, rejects a repeated last move, and deducts coins before granting the extra reward
func (m *GomokuManager) HandleSingleReward(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	pid, _ := sess.PlayerInfo()

	bad := func() {
		_ = sess.SendJSON(4601, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ"})
	}
	fail := func() {
		_ = sess.SendJSON(4601, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FAIL"})
	}
	if pid == 0 {
		bad()
		return
	}

	// 先校验棋盘长度、棋子值与坐标，避免非法下标访问导致越界
	//
	// Validate board length, stone value, and coordinates first to avoid out-of-range indexing
	board := make([]int32, GomokuCellCount)
	rawBoard, ok := req["board"].([]any)
	if !ok || len(rawBoard) != GomokuCellCount {
		bad()
		return
	}
	for i, v := range rawBoard {
		n, ok := v.(float64)
		if !ok {
			bad()
			return
		}
		board[i] = int32(n)
	}
	self := int32(readInt64Field(req, "self"))
	if self != 1 && self != 2 {
		bad()
		return
	}
	opponent := int32(1)
	if self == 1 {
		opponent = 2
	}
	row := int(readInt64Field(req, "lastRow"))
	col := int(readInt64Field(req, "lastCol"))
	if !gomokuValid(row, col) || board[gomokuIdx(row, col)] != self {
		bad()
		return
	}
	// 服务端按交替落子规则重放棋盘合法性：self 先手时己方子数与对方子数相等或多一
	// 客户端构造的全己方五连棋盘无法满足该约束，因此不再仅凭 hasFiveInRow 就发奖
	//
	// The server replays board legality under alternating-turn rules: with self moving first, its stone count equals or exceeds the opponent's by one
	// A client-forged board made entirely of self stones cannot satisfy this constraint, so hasFiveInRow alone no longer authorizes a grant
	selfCount, opponentCount := 0, 0
	for _, stone := range board {
		switch stone {
		case self:
			selfCount++
		case opponent:
			opponentCount++
		default:
			if stone != 0 {
				bad()
				return
			}
		}
	}
	if selfCount != opponentCount && selfCount != opponentCount+1 {
		fail()
		return
	}
	if !hasFiveInRow(board, row, col, self) {
		fail()
		return
	}

	// 当日领取次数用尽或重复上一次获胜落子时拒绝，防止同一局反复提交领取
	//
	// Reject the request when today's claim limit is used or the winning move repeats the last claim
	ledger := gomokuLoadLedger(e, pid)
	if ledger.Count >= gomokuDailyClaimLimit {
		fail()
		return
	}
	// 以整盘棋子与最后落子组成指纹，避免同一局换坐标重复领取又误伤棋盘不同的新局
	//
	// Build a fingerprint from the full board and last move so a replay of the same game is caught without rejecting a different board
	var fp strings.Builder
	fp.WriteString(strconv.Itoa(int(self)))
	fp.WriteString(":")
	fp.WriteString(strconv.Itoa(row))
	fp.WriteString(":")
	fp.WriteString(strconv.Itoa(col))
	fp.WriteString(":")
	for _, stone := range board {
		fp.WriteByte(byte('0' + stone))
	}
	boardKey := fp.String()
	if ledger.LastBoard == boardKey {
		fail()
		return
	}

	useCoin := false
	switch v := req["is_use_game_coin"].(type) {
	case bool:
		useCoin = v
	case float64:
		useCoin = v != 0
	}

	// 使用游戏币时先真实扣除，余额不足或落库失败都不进入发奖流程
	//
	// When coins are used, deduct them first so an insufficient balance or a persistence error grants nothing
	if useCoin {
		ok, err := e.ConsumeItem(pid, gomokuGameCoinItemID, gomokuGameCoinCost)
		if !ok || err != nil {
			fail()
			return
		}
	}
	items := []map[string]any{e.buildSinglePackItem(gomokuRewardItemID, gomokuSingleRewardNum)}
	extraRewards := []map[string]any{}
	if _, _, err := e.GrantItem(pid, gomokuRewardItemID, gomokuSingleRewardNum); err != nil {
		fail()
		return
	}
	if useCoin {
		if _, _, err := e.GrantItem(pid, gomokuRewardItemID, gomokuExtraRewardNum); err != nil {
			fail()
			return
		}
		extraRewards = append(extraRewards, e.buildSinglePackItem(gomokuRewardItemID, gomokuExtraRewardNum))
	}
	ledger.Count++
	ledger.LastBoard = boardKey
	ledger.LastRow = row
	ledger.LastCol = col
	gomokuSaveLedger(e, pid, ledger)
	_ = sess.SendJSON(4601, pkt.Head.PacketID, map[string]any{
		"status":       "StatusCode_OK",
		"items":        items,
		"extraRewards": extraRewards,
		"isSelfWin":    true,
	})
}

// gomokuStakeIntent 记录首位玩家上报的押注意图，按上限截断后用于配对时真实扣费
//
// gomokuStakeIntent stores the first player's declared stake intent, capped before any real deduction at pairing time
type gomokuStakeIntent struct {
	coinNum uint32
}

// gomokuDeductStakes 在配对时按真实余额扣除双方押注并返回实际扣除额
// 扣费在 gomoku 锁之外执行，因为 ConsumeItem 内部自锁 invMu，持 gomoku 锁调用会造成锁序倒置
// 任一方余额不足时退还已成功扣除的一方，双方实际押注都记为零
//
// gomokuDeductStakes deducts both players' stakes from real balances and returns the amounts actually deducted
// Deduction runs outside the gomoku lock because ConsumeItem locks invMu internally and calling it under the gomoku lock would invert lock order
// When either balance is insufficient, any successful deduction is refunded and both recorded stakes stay zero
func gomokuDeductStakes(e *Engine, p1, p2 uint32, coinNum uint32) (int64, int64) {
	if e == nil || coinNum == 0 || p1 == 0 || p2 == 0 {
		return 0, 0
	}
	if coinNum > gomokuMaxStakeReward {
		coinNum = gomokuMaxStakeReward
	}
	amount := int64(coinNum)
	ok1, err1 := e.ConsumeItem(p1, gomokuGameCoinItemID, amount)
	if !ok1 || err1 != nil {
		return 0, 0
	}
	ok2, err2 := e.ConsumeItem(p2, gomokuGameCoinItemID, amount)
	if !ok2 || err2 != nil {
		_, _, _ = e.GrantItem(p1, gomokuGameCoinItemID, amount)
		return 0, 0
	}
	return amount, amount
}

// gomokuRefundStakes 在配对失败或棋盘复位前退还已扣押的押注，避免扣费后对局未开始造成损失
//
// gomokuRefundStakes returns recorded escrows before a failed pairing or board reset so a deduction without a match causes no loss
func gomokuRefundStakes(e *Engine, b *gomokuBoard) {
	if e == nil || b == nil || !b.EscrowDone {
		return
	}
	if b.EscrowP1 > 0 {
		_, _, _ = e.GrantItem(b.Player1, gomokuGameCoinItemID, b.EscrowP1)
	}
	if b.EscrowP2 > 0 {
		_, _, _ = e.GrantItem(b.Player2, gomokuGameCoinItemID, b.EscrowP2)
	}
	b.EscrowP1 = 0
	b.EscrowP2 = 0
	b.EscrowDone = false
}

// HandleOnlineReady 处理 4602 就绪请求，凑齐两人时按真实余额扣押注并置为 Start 推送 4606 配对通知
//
// HandleOnlineReady handles the 4602 ready request and escrows real stakes before starting a two-player match and pushing 4606
func (m *GomokuManager) HandleOnlineReady(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")
	pid, _ := sess.PlayerInfo()
	declared := uint32(readUint32Field(req, "coin_num"))
	if declared > gomokuMaxStakeReward {
		declared = gomokuMaxStakeReward
	}

	m.mu.Lock()
	b := m.boardOrCreate(boardID)
	if pid == 0 || (b.State != gomokuStatusNone && pid != b.Player1 && pid != b.Player2) {
		m.mu.Unlock()
		_ = sess.SendJSON(4603, pkt.Head.PacketID, map[string]any{"status": "StatusCode_FAIL"})
		return
	}
	intent := gomokuStakeIntent{coinNum: b.CoinNum}
	if b.Player1 == 0 || b.Player1 == pid {
		b.Player1 = pid
		if b.CoinNum == 0 {
			b.CoinNum = declared
			intent.coinNum = declared
		}
	} else if b.Player2 == 0 || b.Player2 == pid {
		b.Player2 = pid
	}
	p1, p2 := b.Player1, b.Player2
	shouldPair := p1 != 0 && p2 != 0 && p1 != p2 && b.State == gomokuStatusNone && !b.EscrowDone
	m.mu.Unlock()

	if shouldPair {
		// 配对时按真实余额扣押注，扣费成功后才进入 Start 状态
		//
		// Stakes are escrowed from real balances at pairing, and only successful deduction enters the Start state
		escrow1, escrow2 := gomokuDeductStakes(e, p1, p2, intent.coinNum)
		m.mu.Lock()
		if b.Player1 == p1 && b.Player2 == p2 && b.State == gomokuStatusNone && !b.EscrowDone {
			b.EscrowP1, b.EscrowP2 = escrow1, escrow2
			b.EscrowDone = true
			b.State = gomokuStatusStart
			b.FirstPlayer = p1
			b.NextPlayer = p1
			b.Board = [GomokuCellCount]int32{}
		} else if escrow1 > 0 || escrow2 > 0 {
			if escrow1 > 0 {
				_, _, _ = e.GrantItem(p1, gomokuGameCoinItemID, escrow1)
			}
			if escrow2 > 0 {
				_, _, _ = e.GrantItem(p2, gomokuGameCoinItemID, escrow2)
			}
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	first, p1, p2 := b.FirstPlayer, b.Player1, b.Player2
	paired := p1 != 0 && p2 != 0 && p1 != p2 && b.State != gomokuStatusNone
	participants := []uint32{p1, p2}
	m.mu.Unlock()
	_ = sess.SendJSON(4603, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	if !paired {
		return
	}
	// 4606 通知只携带 status 与 first_player_id 两个字段，棋盘编号不在配对时下发
	// 客户端用 4602 请求中已有的棋盘编号自行发起 4609 拉取棋盘
	//
	// The 4606 notice carries only status and first_player_id, so the board ID is not sent at pairing
	// The client pulls the board through 4609 using the board ID established by 4602
	notice := map[string]any{
		"status":          "StatusCode_OK",
		"first_player_id": strconv.FormatInt(int64(first), 10),
	}
	e.broadcastGomoku(participants, 4606, notice)
}

// HandleOnlineWatch 处理 4604 观战请求并广播 4607 观战通知
//
// HandleOnlineWatch handles the 4604 watch request and broadcasts the 4607 watch notice
func (m *GomokuManager) HandleOnlineWatch(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")
	pid, _ := sess.PlayerInfo()

	m.mu.Lock()
	b := m.boardOrCreate(boardID)
	b.Watchers[pid] = true
	participants := b.participants()
	m.mu.Unlock()

	_ = sess.SendJSON(4605, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	// 4607 通知以 status 作为客户端判定依据，棋盘编号沿用观战请求中已有的实例
	//
	// The 4607 notice uses status as the client decision field and the client keeps using the board ID from the watch request
	e.broadcastGomoku(participants, 4607, map[string]any{
		"status":    "StatusCode_OK",
		"player_id": pid,
	})
}

// HandleGetChessboard 处理 4609 棋盘查询请求并以 4610 返回 169 格完整棋盘
//
// HandleGetChessboard handles the 4609 query and returns the full 169-cell board in 4610
func (m *GomokuManager) HandleGetChessboard(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")

	m.mu.Lock()
	b := m.boardOrCreate(boardID)
	cells := make([]int32, GomokuCellCount)
	copy(cells, b.Board[:])
	chessPlayers := []map[string]any{}
	if b.Player1 != 0 {
		chessPlayers = append(chessPlayers, briefInfo(b.Player1))
	}
	if b.Player2 != 0 {
		chessPlayers = append(chessPlayers, briefInfo(b.Player2))
	}
	watchPlayers := []map[string]any{}
	for pid := range b.Watchers {
		watchPlayers = append(watchPlayers, briefInfo(pid))
	}
	rsp := map[string]any{
		"status":         "StatusCode_OK",
		"boardState":     b.State,
		"chest_players":  chessPlayers,
		"watch_players":  watchPlayers,
		"next_player_id": b.NextPlayer,
		"turn_deadline":  strconv.FormatInt(b.TurnDeadline, 10),
		"board":          cells,
	}
	m.mu.Unlock()

	_ = sess.SendJSON(4610, pkt.Head.PacketID, rsp)
}

// HandleStartPlay 处理 4617 开局请求，置 Playing、启动回合倒计时并广播 4619
// 仅房内对弈双方有权开局，非房内玩家或未配对棋盘拒绝
//
// HandleStartPlay handles the 4617 start request, enters Playing, starts the turn deadline, and broadcasts 4619
// Only the two seated players may start the match, so outsiders and unpaired boards are rejected
func (m *GomokuManager) HandleStartPlay(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")
	pid, _ := sess.PlayerInfo()

	m.mu.Lock()
	b := m.boards[boardID]
	if b == nil || pid == 0 || (pid != b.Player1 && pid != b.Player2) ||
		b.Player1 == 0 || b.Player2 == 0 || b.Player1 == b.Player2 {
		m.mu.Unlock()
		_ = sess.SendJSON(4618, pkt.Head.PacketID, map[string]any{
			"status": "StatusCode_MP_PLAYER_NOT_IN_ROOM", "turn_deadline": "0",
		})
		return
	}
	if b.State == gomokuStatusStart || b.State == gomokuStatusNone {
		b.State = gomokuStatusPlaying
		if b.FirstPlayer == 0 {
			b.FirstPlayer = b.Player1
		}
		if b.NextPlayer == 0 {
			b.NextPlayer = b.FirstPlayer
		}
		b.Board = [GomokuCellCount]int32{}
	}
	b.TurnDeadline = deadlineAfter(GomokuTurnSeconds)
	deadline := b.TurnDeadline
	first := b.FirstPlayer
	participants := b.participants()
	m.mu.Unlock()

	_ = sess.SendJSON(4618, pkt.Head.PacketID, map[string]any{
		"status":        "StatusCode_OK",
		"turn_deadline": strconv.FormatInt(deadline, 10),
	})
	// 4619 通知携带先手编号与回合截止时间，广播给对弈双方与观战者
	//
	// The 4619 notice carries the first player ID and turn deadline, broadcast to both chess players and watchers
	e.broadcastGomoku(participants, 4619, map[string]any{
		"status":          "StatusCode_OK",
		"first_player_id": first,
		"turn_deadline":   strconv.FormatInt(deadline, 10),
	})
}

// HandlePlaceStone 处理 4611 落子请求，校验轮次与占位后写子、判五连并广播 4612/4613 与结算
//
// HandlePlaceStone handles the 4611 placement request, validates turn and occupancy, writes the stone, checks five-in-a-row, and broadcasts 4612/4613 plus settlement
func (m *GomokuManager) HandlePlaceStone(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")
	row := int(readInt64Field(req, "row"))
	col := int(readInt64Field(req, "col"))
	pid, _ := sess.PlayerInfo()

	m.mu.Lock()
	b := m.boards[boardID]
	if b == nil {
		m.mu.Unlock()
		_ = sess.SendJSON(4612, pkt.Head.PacketID, map[string]any{"status": "StatusCode_GAME_CARD_NOT_EXISTS"})
		return
	}
	reply := func(status string, win bool, next uint32, deadline int64) {
		_ = sess.SendJSON(4612, pkt.Head.PacketID, map[string]any{
			"status":         status,
			"is_win":         win,
			"next_player_id": next,
			"turn_deadline":  strconv.FormatInt(deadline, 10),
		})
	}
	if b.State != gomokuStatusPlaying {
		next, deadline := b.NextPlayer, b.TurnDeadline
		m.mu.Unlock()
		reply("StatusCode_MP_NOT_STARTING", false, next, deadline)
		return
	}
	if pid != b.NextPlayer || b.chessOf(pid) == 0 {
		next, deadline := b.NextPlayer, b.TurnDeadline
		m.mu.Unlock()
		reply("StatusCode_MP_TEAM_NOT_READY", false, next, deadline)
		return
	}
	if !gomokuValid(row, col) || b.Board[gomokuIdx(row, col)] != 0 {
		next, deadline := b.NextPlayer, b.TurnDeadline
		m.mu.Unlock()
		reply("StatusCode_BAD_REQ", false, next, deadline)
		return
	}

	chess := b.chessOf(pid)
	b.Board[gomokuIdx(row, col)] = chess
	win := hasFiveInRow(b.Board[:], row, col, chess)
	next, deadline := b.NextPlayer, b.TurnDeadline
	players := [2]uint32{b.Player1, b.Player2}
	watchers := make([]uint32, 0, len(b.Watchers))
	for watcher := range b.Watchers {
		watchers = append(watchers, watcher)
	}
	escrow1, escrow2 := b.EscrowP1, b.EscrowP2
	if win {
		b.State = gomokuStatusOver
		b.Winner = pid
		b.OverReason = gomokuOverWin
		b.reset()
	} else {
		b.NextPlayer = b.opponentOf(pid)
		b.TurnDeadline = deadlineAfter(GomokuTurnSeconds)
		next, deadline = b.NextPlayer, b.TurnDeadline
	}
	m.mu.Unlock()

	reply("StatusCode_OK", win, next, deadline)
	// 4613 通知携带行列、棋子值、下一手玩家、截止时间与胜利标记，棋子值取对弈者的整数编号
	//
	// The 4613 notice carries row, col, chess, next player ID, turn deadline, and the win flag, with the chess value taken directly from the player's integer stone
	e.broadcastGomoku(append(players[:], watchers...), 4613, map[string]any{
		"status":         "StatusCode_OK",
		"row":            int32(row),
		"col":            int32(col),
		"chess":          chess,
		"next_player_id": next,
		"turn_deadline":  strconv.FormatInt(deadline, 10),
		"is_win":         win,
	})
	if win {
		e.settleGomoku(boardID, players[0], players[1], pid, escrow1, escrow2, gomokuOverWin)
	}
}

// HandleLeave 处理 4614 离开请求，广播 4616 并在对弈者中途离开时判对手获胜结算
//
// HandleLeave handles the 4614 leave request, broadcasts 4616, and settles the match for the opponent when a chess player leaves mid-game
func (m *GomokuManager) HandleLeave(e *Engine, sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	boardID := readInt64Field(req, "id")
	pid, _ := sess.PlayerInfo()

	m.mu.Lock()
	b := m.boards[boardID]
	if b == nil {
		m.mu.Unlock()
		_ = sess.SendJSON(4615, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
		return
	}
	isPlayer := pid == b.Player1 || pid == b.Player2
	winner := b.opponentOf(pid)
	inGame := b.State == gomokuStatusPlaying || b.State == gomokuStatusStart
	players := [2]uint32{b.Player1, b.Player2}
	watchers := make([]uint32, 0, len(b.Watchers))
	for watcher := range b.Watchers {
		watchers = append(watchers, watcher)
	}
	escrow1, escrow2 := b.EscrowP1, b.EscrowP2
	delete(b.Watchers, pid)
	if isPlayer && inGame && winner != 0 {
		b.State = gomokuStatusOver
		b.Winner = winner
		b.OverReason = gomokuOverLeave
		b.reset()
	} else if isPlayer {
		if pid == b.Player1 {
			b.Player1 = 0
		}
		if pid == b.Player2 {
			b.Player2 = 0
		}
	}
	m.mu.Unlock()

	_ = sess.SendJSON(4615, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
	leaveParticipants := append([]uint32{pid, winner}, watchers...)
	// 4616 通知携带离开者编号与是否对弈者，供客户端从玩家表或观战表移除对应成员
	//
	// The 4616 notice carries the leaving player ID and whether the leaver was a chess player so the client removes the member from the player or watcher list
	e.broadcastGomoku(leaveParticipants, 4616, map[string]any{
		"status":    "StatusCode_OK",
		"player_id": pid,
		"is_player": isPlayer,
	})
	if isPlayer && inGame && winner != 0 {
		e.settleGomoku(boardID, players[0], players[1], winner, escrow1, escrow2, gomokuOverLeave)
	}
}

// OnFurnitureRemoved 在棋盘家具被拆除时以 Furniture 原因结束对局并通知双方
//
// OnFurnitureRemoved settles an active match with the Furniture reason when its board furniture is removed
func (m *GomokuManager) OnFurnitureRemoved(e *Engine, boardID int64) {
	m.mu.Lock()
	b := m.boards[boardID]
	if b == nil {
		m.mu.Unlock()
		return
	}
	if b.State == gomokuStatusPlaying || b.State == gomokuStatusStart {
		b.State = gomokuStatusOver
		b.Winner = 0
		b.OverReason = gomokuOverFurniture
	}
	players := [2]uint32{b.Player1, b.Player2}
	escrow1, escrow2 := b.EscrowP1, b.EscrowP2
	m.mu.Unlock()

	e.settleGomoku(b.ID, players[0], players[1], 0, escrow1, escrow2, gomokuOverFurniture)
}

// settleGomoku 向双方分别推送 4620 结算通知与 4608 移除通知，调用方须在持锁状态下完成状态更新
// 奖金为基础奖励加上胜方在配对时真实扣除并落库的押注额，客户端上报的 coin_num 不参与结算
//
// settleGomoku pushes a 4620 settlement and a 4608 remove notice to both players using the supplied settled state
// The prize is the base reward plus the winner's stake actually deducted and persisted at pairing, so a client-supplied coin_num cannot affect settlement
func (e *Engine) settleGomoku(boardID int64, player1, player2, winner uint32, escrowP1, escrowP2 int64, reason string) {
	// 4608 通知携带状态、胜者编号与结束原因，棋盘编号沿用对局中已有的实例
	//
	// The 4608 notice sends status, winner ID, and over reason while the client keeps the board ID from the ongoing match
	remove := map[string]any{
		"status":      "StatusCode_OK",
		"winner_id":   strconv.FormatInt(int64(winner), 10),
		"over_reason": reason,
	}
	escrow := int64(0)
	if winner != 0 {
		if winner == player1 {
			escrow = escrowP1
		} else if winner == player2 {
			escrow = escrowP2
		}
	}
	if escrow < 0 {
		escrow = 0
	}
	reward := gomokuSingleRewardNum + escrow
	for _, pid := range []uint32{player1, player2} {
		if pid == 0 {
			continue
		}
		sess, ok := e.getOnlineSession(pid)
		if !ok || sess == nil {
			continue
		}
		isWin := winner != 0 && pid == winner
		items := []map[string]any{}
		if isWin {
			items = append(items, e.buildSinglePackItem(gomokuRewardItemID, reward))
			if _, _, err := e.GrantItem(pid, gomokuRewardItemID, reward); err != nil {
				items = []map[string]any{}
			}
		}
		_ = sess.SendJSON(4620, 0, map[string]any{
			"status":      "StatusCode_OK",
			"id":          strconv.FormatInt(boardID, 10),
			"is_win":      isWin,
			"over_reason": reason,
			"items":       items,
		})
		_ = sess.SendJSON(4608, 0, remove)
	}
}
