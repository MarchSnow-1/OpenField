// 本文件实现委托任务 DelegateQuest 的制作进度与奖励池领奖，委托使用 1723/1725 任务协议并通过 1718 任务通知刷新进度
// 制作成功后按 Achieve 条件类型把产出物数量写入 QuestProgress，达标后按 Quest.Reward 奖励池发放奖励
//
// This file implements DelegateQuest crafting progress and reward-pool claims using the 1723/1725 quest protocol and the 1718 quest notice
// After a successful craft it writes the output item count into QuestProgress by the Achieve condition type and grants the configured Quest.Reward pool once all conditions are met
package game

import (
	"log"
	"sort"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	commissionQuestType = "EQuestType_DelegateQuest"

	// commissionQuestNewType 是 Quest.bytes 中委托任务的新类型值，区别于 RandomEventQuest 的 7
	// commissionQuestNewType is the NewType value for delegate quests in Quest.bytes and differs from RandomEventQuest 7
	commissionQuestNewType uint32 = 8

	// 下面三个条件类型对应生活制作的产出物数量条件，取自 EAchieveCondition 枚举
	// The following condition types count crafted output items and come from the EAchieveCondition enum
	commissionCondHandicraftNum uint32 = 55
	commissionCondMakeNum       uint32 = 56
	commissionCondSpinNum       uint32 = 57
)

// 制作前先快照产出物库存，只有库存增加才推进委托条件，失败或未入库的制作不计入委托进度
//
// The output count is snapshotted before crafting and only an increase advances delegate conditions, keeping failed or unstored crafts out of quest progress
func (e *Engine) handleLifeCraftTracked(sess *netx.Session, pkt netx.Packet, rspID uint32, lifeType int32, recipeKey string) {
	outputItem := e.commissionCraftOutput(pkt, lifeType, recipeKey)
	before := int64(0)
	if outputItem != 0 {
		before = e.loadInventory(playerIDOf(sess))[outputItem]
	}
	e.HandleLifeCraft(sess, pkt, rspID, lifeType, recipeKey)
	if outputItem == 0 {
		return
	}
	after := e.loadInventory(playerIDOf(sess))[outputItem]
	gained := after - before
	if gained <= 0 {
		return
	}
	e.advanceDelegateCraft(sess, playerIDOf(sess), lifeType, outputItem, uint32(gained))
}

func playerIDOf(sess *netx.Session) uint32 {
	if sess == nil {
		return 0
	}
	pid, _ := sess.PlayerInfo()
	return pid
}

// 配置缺失或配方无产出时记录日志并返回零，调用方据此跳过委托推进
// Missing config or a recipe without output logs and returns zero so callers skip quest advancement
func (e *Engine) commissionCraftOutput(pkt netx.Packet, lifeType int32, recipeKey string) uint32 {
	if e.tables == nil {
		return 0
	}
	req := e.decodeReqMap(pkt)
	recipeID := readUint32Field(req, recipeKey)
	if recipeID == 0 {
		log.Printf("[commission] craft request without %s, lifeType=%d", recipeKey, lifeType)
		return 0
	}
	recipe, ok := e.tables.LifeRecipe(lifeType, recipeID)
	if !ok || recipe == nil || recipe.OutputItemID == 0 {
		log.Printf("[commission] craft recipe missing output, lifeType=%d recipe=%d", lifeType, recipeID)
		return 0
	}
	return recipe.OutputItemID
}

func commissionCondTypeForLife(lifeType int32) uint32 {
	switch lifeType {
	case gamedata.LifeTypeHandicraft:
		return commissionCondHandicraftNum
	case gamedata.LifeTypeMaking:
		return commissionCondMakeNum
	case gamedata.LifeTypeSewing:
		return commissionCondSpinNum
	default:
		return 0
	}
}

// 进度与任务状态复用 ProgressionState 的 QuestProgress 与 AcceptedQuests，使制作计数与任务面板读取同一份账本
//
// Progress and quest status reuse QuestProgress and AcceptedQuests from ProgressionState so crafting counts and the quest panel read one ledger
func (e *Engine) advanceDelegateCraft(sess *netx.Session, pid uint32, lifeType int32, itemID uint32, gained uint32) {
	if e.tables == nil || pid == 0 || gained == 0 {
		return
	}
	condType := commissionCondTypeForLife(lifeType)
	if condType == 0 {
		return
	}

	e.invMu.Lock()
	st := e.loadProgression(pid)
	updatedQuests := make([]map[string]any, 0)
	updatedAchieves := make([]map[string]any, 0)

	activeIDs := make([]uint32, 0, len(st.AcceptedQuests))
	for qid, status := range st.AcceptedQuests {
		if status == "QuestStatus_InProgress" || status == "QuestStatus_IN_PROGRESS" {
			activeIDs = append(activeIDs, qid)
		}
	}
	sort.Slice(activeIDs, func(i, j int) bool { return activeIDs[i] < activeIDs[j] })

	for _, qid := range activeIDs {
		meta, ok := e.tables.Quests[qid]
		if !ok || meta.NewType != commissionQuestNewType {
			continue
		}
		conds := e.tables.QuestConditions[qid]
		if len(conds) == 0 {
			continue
		}
		hit := false
		for _, cid := range conds {
			cond, ok := e.tables.Achieves[cid]
			if !ok {
				log.Printf("[commission] achieve condition config missing, quest=%d condition=%d", qid, cid)
				continue
			}
			if cond.CondType != condType {
				continue
			}
			matched := false
			for _, param := range cond.Params {
				if param == itemID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			need := cond.CountParam
			if need == 0 {
				need = 1
			}
			if st.QuestProgress[cid] >= need {
				continue
			}
			st.QuestProgress[cid] += gained
			if st.QuestProgress[cid] > need {
				st.QuestProgress[cid] = need
			}
			hit = true
			updatedAchieves = append(updatedAchieves, map[string]any{
				"achieveId": cid,
				"count":     st.QuestProgress[cid],
			})
		}
		if !hit {
			continue
		}
		allDone := true
		for _, cid := range conds {
			need := uint32(1)
			if cond, ok := e.tables.Achieves[cid]; ok && cond.CountParam > 0 {
				need = cond.CountParam
			}
			if st.QuestProgress[cid] < need {
				allDone = false
				break
			}
		}
		status := "QuestStatus_InProgress"
		if allDone {
			status = "QuestStatus_Completed"
			if meta.IsImmedReward {
				status = "QuestStatus_Finish"
			}
		}
		st.AcceptedQuests[qid] = status
		updatedQuests = append(updatedQuests, e.buildQuestProto(qid, status, st.QuestProgress))
	}

	if len(updatedQuests) > 0 {
		if err := e.saveProgression(pid, st); err != nil {
			log.Printf("[commission] save quest progress failed, pid=%d err=%v", pid, err)
		}
	}
	e.invMu.Unlock()

	if len(updatedAchieves) > 0 {
		_ = sess.SendJSON(1720, 0, map[string]any{
			"status":   progStatusOK,
			"achieves": updatedAchieves,
		})
	}
	if len(updatedQuests) > 0 {
		_ = sess.SendJSON(1718, 0, map[string]any{
			"status": progStatusOK,
			"quests": updatedQuests,
		})
	}
}

func (e *Engine) handleQuestClaimDispatch(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	if isDelegateQuestType(req["questType"]) {
		e.handleDelegateQuestReward(sess, pkt)
		return
	}
	e.handleClaimQuestReward(sess, pkt)
}

// 请求可能携带枚举名或数值编码，两种形式都识别为委托任务
// Requests may carry an enum name or a numeric encoding, and both forms count as delegate quests
func isDelegateQuestType(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == commissionQuestType || typed == "8"
	case float64:
		return uint32(typed) == commissionQuestNewType
	case int:
		return uint32(typed) == commissionQuestNewType
	case int32:
		return uint32(typed) == commissionQuestNewType
	case uint32:
		return typed == commissionQuestNewType
	default:
		return false
	}
}

// 配置缺失、任务未完成或重复领取时只回状态，不发放任何道具
//
// Missing config, an unfinished quest, or a repeated claim replies with a status and grants nothing
func (e *Engine) handleDelegateQuestReward(sess *netx.Session, pkt netx.Packet) {
	pid := playerIDOf(sess)
	req := e.decodeReqMap(pkt)
	qid := readUint32Field(req, "questId")

	e.lockPlayer(pid)
	st := e.loadProgression(pid)
	deny := func(status string) {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{"status": status})
	}
	if st.QuestRewarded[qid] {
		deny(progStatusRepeated)
		return
	}
	if e.tables == nil {
		deny(progStatusNotFound)
		return
	}
	meta, ok := e.tables.Quests[qid]
	if !ok || meta.NewType != commissionQuestNewType {
		deny(progStatusNotFound)
		return
	}
	if !e.questClaimEligible(qid, &st) {
		deny(progStatusQuestUndone)
		return
	}
	rewards := e.tables.PoolRewards(meta.RewardID)
	if len(rewards) == 0 {
		log.Printf("[commission] reward pool has no items, quest=%d pool=%d", qid, meta.RewardID)
		deny(progStatusNotFound)
		return
	}

	grant := func() error {
		for _, reward := range rewards {
			if reward.ItemID == 0 || reward.Count == 0 {
				continue
			}
			if _, _, err := e.GrantItem(pid, reward.ItemID, int64(reward.Count)); err != nil {
				return err
			}
		}
		return nil
	}
	mark := func() {
		st.QuestRewarded[qid] = true
		st.AcceptedQuests[qid] = "QuestStatus_Finish"
	}
	if err := e.claimProgressionGrantLocked(pid, &st, mark, grant); err != nil {
		e.unlockPlayer(pid)
		_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{"status": progStatusSysErr})
		return
	}
	e.unlockPlayer(pid)

	items := make([]map[string]any, 0, len(rewards))
	for _, reward := range rewards {
		if reward.ItemID == 0 || reward.Count == 0 {
			continue
		}
		items = append(items, e.buildSinglePackItem(reward.ItemID, int64(reward.Count)))
	}
	quest := e.buildQuestProto(qid, "QuestStatus_Finish", st.QuestProgress)
	_ = sess.SendJSON(1726, pkt.Head.PacketID, map[string]any{
		"status": progStatusOK,
		"quest":  quest,
		"items":  items,
	})
	_ = sess.SendJSON(1718, 0, map[string]any{
		"status": progStatusOK,
		"quests": []map[string]any{quest},
	})
}
