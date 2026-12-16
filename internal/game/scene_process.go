// 本文件实现正常模式下大世界场景探索点数的现算回填
// 每次响应 1871 时按玩家存档中已持久化的收集、区域、挑战、谜题与景点状态重新计数
// 现算使只有完成状态而没有点数记录的存档也能计入，增量写入点遗漏也不会让存档与下发点数脱节
//
// This file computes big-world scene exploration points on demand outside MemorialMode
// Every 1871 response recounts from persisted collection, area, challenge, riddle, and scenic-spot state in the player archive
// Recomputing on demand lets archives holding only completion state without point records count at issuance, and a missed incremental write cannot drift the archive away from the issued points
package game

// 场景进度类型编号与协议枚举 EUISceneProgressType 对齐
// 本文件只消费静态表中总数非零的类型，枚举中其余类型在当前数据中没有可计入的分母
//
// Scene progress type ids align with the protocol enum EUISceneProgressType
// This file only consumes types whose static total is non-zero, because the remaining enum types have no denominator to count against in current data
const (
	sceneProgressScenicSpot  uint32 = 0
	sceneProgressAreaSetting uint32 = 12
	sceneProgressChallenge   uint32 = 14
	sceneProgressRiddle      uint32 = 15
)

// sceneProgressCollectTypeByProgressType 把进度类型映射到 CollectionItem.NewCollectionType
// 映射由静态数据实证得出：对应关系行中的收集物分类与进度总量逐场景吻合
//
// sceneProgressCollectTypeByProgressType maps a progress type to CollectionItem.NewCollectionType
// Static data proves the mapping because per-scene collection categories in relation rows match the progress totals
var sceneProgressCollectTypeByProgressType = map[uint32]uint32{
	1: 2,
	3: 8,
	4: 7,
	5: 6,
	6: 1,
	7: 3,
	8: 4,
	9: 5,
}

// sceneProcessMapsEqual 判断两份场景点数映射是否内容一致
// 点数未变化时跳过写回可以让重复请求保持零写入，从而不为只读查询放大存档 IO
//
// sceneProcessMapsEqual reports whether two scene point maps hold identical entries
// Skipping the write-back while points stay unchanged keeps repeated requests write-free, so read-only queries do not amplify archive IO
func sceneProcessMapsEqual(a, b map[uint32]uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for sceneID, proc := range a {
		if b[sceneID] != proc {
			return false
		}
	}
	return true
}

// sceneCodeOfScene 把场景编号换算为收集物编号中编码场景的数字段
// 千级场景在个位数前加 50 以区分同尾数的小场景，编码结果与关系行和收集物编号前缀实证一致
//
// sceneCodeOfScene converts a scene ID into the digit segment that encodes the scene in collection item IDs
// Thousand-level scenes add 50 before the last digit to stay distinct from small scenes sharing it, and the result matches relation rows and collection ID prefixes in static data
func sceneCodeOfScene(sceneID uint32) uint32 {
	if sceneID >= 1000 && sceneID < 9000 {
		return 50 + sceneID%100
	}
	return sceneID % 100
}

// collectionEntrySceneCode 从收集物条目编号末段前两位取出场景段
// 条目编号的分类段之后两位即场景段，因为水晶与拍照条目只出现在收集物表中而不在任何关系行中
//
// collectionEntrySceneCode reads the scene segment from the two digits after the category segment of a collection entry ID
// Those two digits are the scene segment because crystal and photo entries appear only in the collection table and in no relation row
func collectionEntrySceneCode(entryID uint32) uint32 {
	return (entryID / 1000) % 100
}

// resolvedCollectionEntry 把存档中的收集编号归一为 CollectionItem 条目编号并返回其分类
// 请求侧可能传入条目自身的道具编号，此时经 Item.RelateID 才能命中同一条配置并取到正确的场景段
//
// resolvedCollectionEntry normalizes a stored collection ID to its CollectionItem entry ID and returns its category
// Requests may carry the entry's own item ID, which only reaches the same row through Item.RelateID so the scene segment stays correct
func (e *Engine) resolvedCollectionEntry(itemID uint32) (entryID uint32, collectType uint32, ok bool) {
	if e == nil || e.tables == nil || itemID == 0 {
		return 0, 0, false
	}
	rows, err := e.tables.LoadSheet("CollectionItem", "CollectionItem")
	if err != nil {
		return 0, 0, false
	}
	entryID = itemID
	row, found := rows[int32(entryID)]
	if !found {
		item, hasItem := e.tables.Items[itemID]
		if !hasItem || item.RelateID == 0 {
			return 0, 0, false
		}
		entryID = item.RelateID
		row, found = rows[int32(entryID)]
		if !found {
			return 0, 0, false
		}
	}
	fd := row.Descriptor().Fields().ByName("NewCollectionType")
	if fd == nil {
		return 0, 0, false
	}
	collectType = uint32(row.Get(fd).Int())
	if collectType == 0 {
		return 0, 0, false
	}
	return entryID, collectType, true
}

// computeSceneProcess 按存档现算每个场景已配置类型的探索点数
// 每类完成数先截断到该类总量以内再求和，总点数按万分比向下取整，因为静态总量与关系行计数之间存在小幅差值而超额完成不应突破满值
// 静态表没有进度总量时返回存档中已有数值，因为该形态下没有可信分母可供现算
//
// computeSceneProcess recomputes exploration points per scene from the archive for every configured type
// Each type count is capped at its own total before summing, and the result is floored to ten-thousandths, because static totals and relation counts differ slightly and over-completion must not exceed full value
// Without progress totals in static tables it returns values already in the archive, because no trustworthy denominator exists for recomputation in that shape
func (e *Engine) computeSceneProcess(pid uint32) map[uint32]uint32 {
	st := e.loadWorldState(pid)
	result := make(map[uint32]uint32, len(st.SceneProgressMap))
	for sceneID, proc := range st.SceneProgressMap {
		result[sceneID] = proc
	}
	if e == nil || e.tables == nil || len(e.tables.SceneProgress) == 0 {
		return result
	}

	collectCounts := make(map[[2]uint32]uint32)
	for itemID, collected := range st.CollectedItems {
		if !collected {
			continue
		}
		entryID, collectType, ok := e.resolvedCollectionEntry(itemID)
		if !ok {
			continue
		}
		collectCounts[[2]uint32{collectType, collectionEntrySceneCode(entryID)}]++
	}

	ext := e.loadWorldExt(pid)
	areas := e.loadAreas(pid)
	owners := combatSceneOwnersFor(e)

	for sceneID, def := range e.tables.SceneProgress {
		code := sceneCodeOfScene(sceneID)
		var doneTotal, allTotal uint32
		for progType, total := range def.Totals {
			if total == 0 {
				continue
			}
			allTotal += total
			var done uint32
			if collectType, isCollect := sceneProgressCollectTypeByProgressType[progType]; isCollect {
				done = collectCounts[[2]uint32{collectType, code}]
			} else {
				switch progType {
				case sceneProgressScenicSpot:
					for battleID, scenes := range owners.flags {
						if scenes[sceneID] && owners.flagTypes[battleID] == 1 && ext.FlagBattleStates[battleID] == "Finish" {
							done++
						}
					}
				case sceneProgressAreaSetting:
					for _, areaID := range sceneSeedConfigFor(e, sceneID).areas {
						if areas[areaID].Unlocked {
							done++
						}
					}
				case sceneProgressChallenge:
					for cid, scenes := range owners.challenges {
						if scenes[sceneID] && (ext.ChallengeBestTimes[cid] > 0 || ext.ChallengeStars[cid] > 0 || ext.ChallengeRewarded[cid]) {
							done++
						}
					}
				case sceneProgressRiddle:
					for rid, scenes := range owners.riddles {
						if scenes[sceneID] && ext.RiddleStates[rid] == "Finish" {
							done++
						}
					}
				}
			}
			if done > total {
				done = total
			}
			doneTotal += done
		}
		if allTotal == 0 {
			continue
		}
		result[sceneID] = doneTotal * 10000 / allTotal
	}
	return result
}
