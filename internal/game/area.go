// 本文件实现区域装置（Area）的关闭、解锁与升级处理器：1901/1903/1905/1907
// 区域状态以 JSON 存入 player_kv（namespace="area"），等级上限取自 AreaLevelData 表；材料与任务条件在调试阶段不做拦截
//
// This file implements area device handlers for close, unlock, level-up, and achievement listing: 1901/1903/1905/1907
// Area state is stored as JSON in player_kv (namespace="area") with level caps from AreaLevelData; materials and mission conditions are not enforced while debugging
package game

import (
	"context"
	"encoding/json"
	"log"

	"openfield/internal/netx"
)

const (
	areaNamespace = "area"
	areaStateKey  = "areas_json"
)

// AreaProgress 记录单个区域装置的开关状态与等级
//
// AreaProgress records the open state and level of one area device
type AreaProgress struct {
	Unlocked bool   `json:"unlocked"`
	Level    uint32 `json:"level"`
}

func (p AreaProgress) toProto(areaID uint32) map[string]any {
	state := "Close"
	if p.Unlocked {
		state = "Unlock"
	}
	return map[string]any{
		"areaId":    areaID,
		"areaState": state,
		"level":     p.Level,
	}
}

func (e *Engine) loadAreas(pid uint32) map[uint32]AreaProgress {
	areas := make(map[uint32]AreaProgress)
	if e.store == nil || pid == 0 {
		return areas
	}
	raw, err := e.store.GetArchiveKV(context.Background(), pid, areaNamespace, areaStateKey)
	if err != nil || raw == "" {
		return areas
	}
	_ = json.Unmarshal([]byte(raw), &areas)
	return areas
}

func (e *Engine) saveAreas(pid uint32, areas map[uint32]AreaProgress) {
	if e.store == nil || pid == 0 {
		return
	}
	if raw, err := json.Marshal(areas); err == nil {
		_ = e.store.SetArchiveKV(context.Background(), pid, areaNamespace, areaStateKey, string(raw))
	}
}

// handleAreaOperate 统一处理区域关闭(1901)、解锁(1903)与升级(1905)，rspID 为对应响应编号
//
// handleAreaOperate handles area close (1901), unlock (1903), and level-up (1905), with rspID as the matching response ID
func (e *Engine) handleAreaOperate(sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	req := e.decodeReqMap(pkt)
	areaID := readUint32Field(req, "areaId")
	msgID := pkt.Head.MsgID

	e.invMu.Lock()
	areas := e.loadAreas(pid)
	p := areas[areaID]
	switch msgID {
	case 1901:
		p.Unlocked = false
	case 1903:
		p.Unlocked = true
		if p.Level == 0 {
			p.Level = 1
		}
	case 1905:
		p.Unlocked = true
		if p.Level == 0 {
			p.Level = 1
		}
		limit := e.tables.AreaMaxLevel(areaID)
		if limit == 0 || p.Level < limit {
			p.Level++
		}
	}
	areas[areaID] = p
	e.saveAreas(pid, areas)
	e.invMu.Unlock()

	log.Printf("[game] Area op=%d pid=%d area=%d unlocked=%v level=%d", msgID, pid, areaID, p.Unlocked, p.Level)
	_ = sess.SendJSON(msgID+1, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"area":   p.toProto(areaID),
	})
}

func (e *Engine) handleAreaAchieveList(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	_ = sess.SendJSON(1908, pkt.Head.PacketID, map[string]any{
		"status":   "StatusCode_OK",
		"areaId":   readUint32Field(req, "areaId"),
		"achieves": []map[string]any{},
	})
}
