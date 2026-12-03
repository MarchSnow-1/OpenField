// 本文件补齐委托任务 DelegateQuest 的制作进度与奖励池领奖，委托使用 1723/1725 任务协议并通过 1718 任务通知刷新进度
// 制作成功后按 Achieve 条件类型把产出物数量写入 QuestProgress，达标后按 Quest.Reward 奖励池发放奖励
//
// This file completes DelegateQuest crafting progress and reward-pool claims using the 1723/1725 quest protocol and the 1718 quest notice
// After a successful craft it writes the output item count into QuestProgress by the Achieve condition type and grants the configured Quest.Reward pool once all conditions are met
package game

import (
	"log"
	"sort"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
)

const (
	// commissionQuestType 是委托任务在 AcceptQuestReq 与 ClaimQuestRewardReq 中携带的任务类型
	// commissionQuestType is the quest type carried by AcceptQuestReq and ClaimQuestRewardReq for delegate quests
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

// handleLifeCraftTracked 包装生活制作处理器，在产出物实际入库后推进匹配的委托条件进度
// 制作请求先记录目标道具库存，再调用原处理器，只有库存增加时才调用委托推进逻辑
//
// handleLifeCraftTracked wraps the life-craft handler and advances matching delegate conditions after the output item is actually stored
// It snapshots the output item count before the original handler and only advances quests when the stored count increases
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

// playerIDOf 返回会话绑定玩家 ID，未绑定时返回零值
// playerIDOf returns the bound player ID of a session and returns zero when no player is bound
func playerIDOf(sess *netx.Session) uint32 {
	if sess == nil {
		return 0
	}
	pid, _ := sess.PlayerInfo()
	return pid
}

// commissionCraftOutput 从制作请求解析配方并返回该配方的产出物 ID，配置缺失时记录日志并返回零
// commissionCraftOutput parses the recipe from a craft request and returns its output item ID, logging and returning zero when config is missing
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

// commissionCondTypeForLife 把生活职业类型映射为对应的产出物数量条件类型
// commissionCondTypeForLife maps a life profession to its corresponding crafted-output condition type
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

// advanceDelegateCraft 把一次制作产出计入进行中的委托条件，并在全部条件达标时把任务置为可领奖状态
// 进度与任务状态复用 ProgressionState 的 QuestProgress 与 AcceptedQuests，随后推送 1718 与 1720 通知
//
// advanceDelegateCraft counts one crafted output into active delegate conditions and marks the quest claimable when every condition is met
// Progress and quest status reuse QuestProgress and AcceptedQuests from ProgressionState, then 1718 and 1720 notices are pushed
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

// handleQuestClaimDispatch 按请求里的任务类型分流委托领奖，其他任务仍交给原有处理器
// handleQuestClaimDispatch routes delegate quest claims to the commission handler while leaving other quests on the original handler
func (e *Engine) handleQuestClaimDispatch(sess *netx.Session, pkt netx.Packet) {
	req := e.decodeReqMap(pkt)
	if isDelegateQuestType(req["questType"]) {
		e.handleDelegateQuestReward(sess, pkt)
		return
	}
	e.handleClaimQuestReward(sess, pkt)
}

// isDelegateQuestType 判断请求中的任务类型是否属于 DelegateQuest，兼容枚举名与数值编码
// isDelegateQuestType reports whether a request quest type is DelegateQuest, accepting both enum names and numeric encodings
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

// handleDelegateQuestReward 处理委托任务领奖，按 Quest.Reward 奖励池发货并写 ProgressionState 账本
// 配置缺失、任务未完成或重复领取时只回状态，不发放任何道具
//
// handleDelegateQuestReward handles delegate quest claims by granting the Quest.Reward pool and recording the ProgressionState ledger
// It replies with a status and grants nothing when config is missing, the quest is unfinished, or the reward was already claimed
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
