# 联机游戏厅与摄影分享

> 覆盖源码：`internal/game/mp_room.go`、`internal/game/photo_share.go`
> 核对基线：`fbe8751`
> 最后核对：2026-12-03

本模块实现联机队伍、信标、房间与摄影分享的服务端流程

## 1. 模块定位与职责边界

### 1.1 负责的范围

| 职责 | 实现位置 | 说明 |
| --- | --- | --- |
| 联机队伍生命周期 | `internal/game/mp_room.go:695-1314` | 建队、换角色、换模式、查队伍、改名、邀请、加入、退出、踢人、解散，状态保存在 `MPManager` 的进程内映射 |
| 信标状态机与频道查询 | `mp_room.go:935-1115` | 放置、移动、召集、收回、成员表同步，以及供 1016 填充 `m_p_beacons` 的频道查询 |
| 准备、开局与房间状态机 | `mp_room.go:1316-1471`、`mp_room.go:1496-1513` | 队伍准备、开局建房、房间准备，开局时分配房间编号 |
| 局内事件、结算与退房 | `mp_room.go:1517-1692` | 事件广播、GameFinish 自动结算与发奖、奖励查询、退出回收 |
| 断线清理与通知扇出 | `mp_room.go:455-567`、`mp_room.go:631-691` | 按玩家编号定向投递 2458/2430/2415/2418/2424/2467 等通知 |
| 通用回包构造与推送 | `mp_room.go:1694-1810` | 构造 2304 时长与 2306 准备态载荷，并由开局与局内事件路径推送 2304 |
| 摄影分享 2551-2564 | `internal/game/photo_share.go:563-1010` | WebP 上传落盘、检索分页、详情、互动、染色抄作业落库与计数、扩容上传格 |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 不把联机队伍与房间状态写入文件或数据库 | `NewMPManager` 只在内存构造两张映射（`mp_room.go:161-166`）；`mp_room.go` 全文无 `store` 写入路径，房间回收仅把指针置 nil（`mp_room.go:664`、`mp_room.go:1581`、`mp_room.go:1665`） |
| 不负责 TCP 帧、会话绑定与编解码 | 通知通过 `getOnlineSession` 取会话后 `SendJSON`（`mp_room.go:455-462`），登记入口 `BindMPSession` 只写引擎索引（`mp_room.go:466-473`） |
| 不负责 opcode 分派 | 分派在 `internal/game/engine.go:960-1013` 的 `switch` 中完成，本模块只提供 handler |
| 不负责照片内容编码或图片变换 | 上传字节经 `os.WriteFile` 原样写入 `photoPath`（`photo_share.go:613`、`photo_share.go:244-246`），源码中未见解码或翻转路径 |
| 不负责照片审核判定 | 上传时 `Status` 固定写为 `photoAuditSuccess`（`photo_share.go:636`）；`AuditStatus_ERROR` 只在详情读取时用于可见性判断（`photo_share.go:855`） |

### 1.3 与相邻模块的边界

| 相邻模块 | 边界 | 源码依据 |
| --- | --- | --- |
| `internal/protocol` | MP 请求用 `decodeReqMap` 解码为 `map[string]any`；摄影请求用 `photoReq` 解码为 `*dynamicpb.Message` | `internal/game/engine.go:1093-1107`、`photo_share.go:334-343` |
| `internal/gamedata` | 模式信息取自 `FindTeamMode`，每日上传上限取自 `GlobalInt` | `mp_room.go:782-805`、`photo_share.go:248-260`、`internal/gamedata/gamedata.go:1277-1289`、`internal/gamedata/gamedata.go:1184-1194` |
| `internal/store` | 照片元数据与互动态走 `ArchiveKVStore`；MP 结算发奖走 `GrantItem`，玩家简述走 `GetPlayer` | `photo_share.go:130`、`photo_share.go:165-239`、`mp_room.go:1595`、`mp_room.go:297-309` |
| `internal/netx` | 通知经会话 `SendJSON(msgID, packetID, body)`，按 `sess.ID()` 去重 | `mp_room.go:475-488`、`mp_room.go:459-461` |
| 场景域 | 频道内非队员信标通知取 `e.scenes.Peers`，主城判断用 `DefaultHubSceneID` | `mp_room.go:540-546`、`mp_room.go:945`、`internal/game/scene.go:27` |

## 2. 核心数据结构与持久化

`MPBeacon` 与 `MPRoom` 对应源码类型 `MPBeaconState` 与 `MPRoomState`，下表按源码类型名列出。

### 2.1 `MPManager`（`mp_room.go:150-157`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `mu` | `sync.RWMutex` | 151 | 保护 `teams`、`byPID` 及队伍内可变字段 |
| `teams` | `map[uint32]*MPTeam` | 152 | 队伍编号到队伍的索引 |
| `byPID` | `map[uint32]uint32` | 153 | 玩家编号到队伍编号的索引 |
| `nextTeamID` | `atomic.Uint32` | 154 | 队伍编号分配器，`Add(1)` 见 `mp_room.go:749` |
| `nextRoomID` | `atomic.Uint32` | 155 | 房间编号分配器，`Add(1)` 见 `mp_room.go:1424` |
| `TeamModeLimits` | `TeamModeLimits` | 156 | 人数上下限回调，类型定义在 `mp_room.go:78`；生产构造处未赋值，测试赋值见 `mp_room_test.go:679` |

共 6 个字段。`NewMPManager` 只初始化 `teams` 与 `byPID`（`mp_room.go:161-166`）

### 2.2 `MPTeam`（`mp_room.go:130-146`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `TeamID` | `uint32` | 131 | 由 `nextTeamID.Add(1)` 分配 |
| `Name` | `string` | 132 | 建队时 `TrimSpace`，长度按 `utf8.RuneCountInString` 校验（`mp_room.go:698-716`） |
| `LeaderID` | `uint32` | 133 | 队长玩家编号 |
| `ModeInfo` | `MPGameModeInfoState` | 134 | 当前玩法模式 |
| `MinMembers` | `uint32` | 135 | 开局人数下限 |
| `MaxMembers` | `uint32` | 136 | 邀请与加入的人数上限 |
| `Members` | `map[uint32]*MPMember` | 137 | 真实成员列表，含未准备成员 |
| `Beacon` | `*MPBeaconState` | 138 | 队伍信标，收回后置 nil |
| `Room` | `*MPRoomState` | 139 | 进行中的玩法房间 |
| `SettledRoom` | `*MPRoomState` | 142 | 最近一次已结算房间，供 2515 与 2517 继续查询 |
| `settledRooms` | `map[uint32]bool` | 145 | 按房间编号记录的结算账本 |

共 11 个字段。`MPMember` 含 `PlayerID`、`CharID`、`Ready`（`mp_room.go:82-86`）；`MPGameModeInfoState` 含 `ModeID`、`SubModeID`、`GameMode`、`GameplayID`（`mp_room.go:90-95`）

### 2.3 `MPBeaconState`（`mp_room.go:99-112`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `BeaconID` | `uint32` | 100 | 源码中仅声明，未见赋值或读取 |
| `OwnerID` | `uint32` | 101 | 等于放置者玩家编号，也是 2424 的字典键 |
| `TeamID` | `uint32` | 102 | 所属队伍 |
| `Name` | `string` | 103 | 快照取自 `team.Name` |
| `Status` | `uint32` | 104 | 取值见 `mpBeaconUnplaced` 至 `mpBeaconStarted`（`mp_room.go:58-62`） |
| `Position` | `ScenePos` | 105 | 定点坐标 |
| `Rotation` | `SceneRot` | 106 | 旋转 |
| `SceneID` | `uint32` | 107 | 信标所在场景 |
| `ChannelID` | `uint32` | 108 | 信标所在频道 |
| `ModeInfo` | `MPGameModeInfoState` | 109 | 模式快照 |
| `Members` | `map[uint32]bool` | 110 | 玩家编号到准备态的全量快照 |
| `CanStart` | `bool` | 111 | 开局条件快照 |

共 12 个字段

### 2.4 `MPRoomState`（`mp_room.go:116-126`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `RoomID` | `uint32` | 117 | 由 `nextRoomID.Add(1)` 分配 |
| `TeamID` | `uint32` | 118 | 所属队伍 |
| `HostID` | `uint32` | 119 | 开局请求者 |
| `GameplayID` | `uint32` | 120 | 取自 `ModeInfo.GameplayID` |
| `PlayMode` | `int32` | 121 | 取自 `ModeInfo.GameMode` |
| `ModeInfo` | `MPGameModeInfoState` | 122 | 模式快照 |
| `Members` | `map[uint32]bool` | 123 | 房间内玩家编号到房间准备态 |
| `StartTime` | `int64` | 124 | `time.Now().UnixMilli()`，13 位 Unix 毫秒（`mp_room.go:1430`） |
| `Settled` | `bool` | 125 | 结算标记 |

共 9 个字段

### 2.5 `PhotoShareManager`（`photo_share.go:128-138`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `mu` | `sync.RWMutex` | 127 | 保护下列映射字段 |
| `store` | `store.ArchiveKVStore` | 128 | 持久化后端 |
| `photoDir` | `string` | 129 | 照片二进制目录，空值时回退 `data/photo`（`photo_share.go:144-146`） |
| `photos` | `map[int64]*PhotoRecord` | 130 | 照片码到元数据 |
| `nextCode` | `atomic.Int64` | 131 | 照片码分配器，构造时写入 `UnixMilli`（`photo_share.go:156`） |
| `dailyUploads` | `map[uint32]photoDailyQuota` | 132 | 玩家当日上传计数 |
| `extraGrids` | `map[uint32]uint32` | 133 | 2563 扩容的额外格数 |
| `likes` | `map[int64]map[uint32]bool` | 134 | 照片码到点赞玩家 |
| `favorites` | `map[uint32]map[int64]bool` | 135 | 玩家到收藏照片码 |

共 9 个字段。`NewPhotoShareManager` 构造后调用 `load`（`photo_share.go:143-160`）

### 2.6 `PhotoRecord`（`photo_share.go:91-111`）

| 字段 | 类型 | 行号 | 说明 |
| --- | --- | --- | --- |
| `Code` | `int64` | 90 | 照片码 |
| `PlayerID` | `uint32` | 91 | 作者玩家编号 |
| `PlayerName` | `string` | 92 | 作者名称 |
| `Head` | `uint32` | 93 | 上传时的头像编号 |
| `Title` | `string` | 94 | 标题 |
| `Tag1` | `string` | 95 | 标签一 |
| `Tag2` | `string` | 96 | 标签二 |
| `Tag3` | `string` | 97 | 标签三 |
| `UploadTime` | `int64` | 98 | `time.Now().Unix()`，10 位 Unix 秒（`photo_share.go:630`） |
| `LikesTotal` | `uint32` | 99 | 点赞总数 |
| `FavoriteTotal` | `uint32` | 100 | 收藏总数 |
| `DyeDownloadTotal` | `uint32` | 101 | 染色抄作业计数 |
| `CameraParam` | `json.RawMessage` | 102 | 相机参数 JSON，空值补 `{}`（`photo_share.go:198-200`） |
| `CharacterID` | `uint32` | 103 | 当前出战角色编号 |
| `OutfitIDs` | `[]uint32` | 104 | 外观编号列表，空值补空切片（`photo_share.go:204-206`） |
| `Outfits` | `json.RawMessage` | 105 | 外观 JSON，空值补 `[]`（`photo_share.go:201-203`） |
| `ActivityID` | `uint32` | 106 | `is_activity` 为真时写 1（`photo_share.go:617-620`） |
| `Status` | `int32` | 107 | 审核态，上传固定为 `photoAuditSuccess` |
| `FilePath` | `string` | 108 | 二进制落盘路径 |

共 19 个字段

### 2.7 持久化

| 数据 | 持久化位置 | 依据 |
| --- | --- | --- |
| `MPManager` 与队伍、信标、房间状态 | 不持久化，进程内映射；服务重启后为空 | `mp_room.go:161-166`、`mp_room.go:741-765`、`mp_room.go:1423-1442` |
| 照片元数据与互动态 | `player_kv(namespace="photo_share", key="all")` 中的一个 `photoShareState` JSON | `photo_share.go:46-48`、`photo_share.go:116-123`、`photo_share.go:224-239` |
| 照片二进制 | `photoDir/<code>.webp`，权限 `0644` | `photo_share.go:244-246`、`photo_share.go:609-616` |
| 每日配额 `photoDailyQuota` | 随 `photoShareState.DailyUploads` 写入 KV | `photo_share.go:83-86`、`photo_share.go:231`、`photo_share.go:598-641` |
| 照片码恢复 | `max(nextCode, st.NextCode, 最大照片码+1)` | `photo_share.go:192-218` |

`load` 与 `save` 的调用约定见 `photo_share.go:162-165` 与 `photo_share.go:221-224`

## 3. 协议与入口清单

`Req` 由 `engine.go:960-1013` 分派，`Rsp` 与 `Notice` 由下列 handler 直接发送

| MsgID | 消息名 | 方向 | Handler | 核心字段与单位 |
| --- | --- | --- | --- | --- |
| 2304 | GenericGameBRsp | 服务端→客户端 | 无（由 `GenericDurationRspBody` 构造） | `generic_msg_id:uint32=1`、`params[0].int_value` 为剩余秒数（`mp_room.go:1699-1704`、`mp_room.go:1741-1747`） |
| 2306 | GenericSceneARsp | 服务端→客户端 | 无（由 `GenericReadyRspBody` 构造） | `generic_msg_id:uint32=3`、`params[0].bool_value` 为准备态（`mp_room.go:1711-1716`、`mp_room.go:1754-1760`） |
| 2406 | MPTeamCreateReq | 客户端→服务端 | `HandleTeamCreate`（`mp_room.go:695`） | `team_name:string`、`mode_id:uint32`、`sub_mode_id:uint32`、`character_id:uint32` |
| 2407 | MPTeamCreateRsp | 服务端→客户端 | 无（由 `HandleTeamCreate` 发送） | `status:enum`、`team_detail:message`；队名空、超过 32 个 rune、纯数字分别回对应状态（`mp_room.go:699-716`） |
| 2412 | MPSwapCharacterReq | 客户端→服务端 | `HandleSwapCharacter`（`mp_room.go:809`） | `character_id:uint32` |
| 2413 | MPSwapCharacterRsp | 服务端→客户端 | 无（由 `HandleSwapCharacter` 发送） | `status:enum`、`new_info:message` |
| 2414 | MPBeaconActionReq | 客户端→服务端 | `HandleBeaconAction`（`mp_room.go:940`） | `action:enum`（PLACE/MOVE/RETIVE/CALL_IN）、`position:message`、`rotation:message`；场景须为 `DefaultHubSceneID`（`mp_room.go:945`） |
| 2415 | MPBeaconActionRsp | 服务端→客户端 | 无（由 `HandleBeaconAction` 发送） | `status:enum`、`beacon:message`、`team_id:uint32`（`mp_room.go:1073-1077`） |
| 2418 | MPTeamBeaconNotice | 服务端→客户端 | 无（由 `sendMPTeamBeaconNotice` 发送） | `status:enum`、`beacon:message`、`team_id:uint32`；只发给队伍成员（`mp_room.go:523-525`） |
| 2419 | MPTeamGameModeChangeReq | 客户端→服务端 | `HandleGameModeChange`（`mp_room.go:833`） | `mode_id:uint32`、`sub_mode_id:uint32` |
| 2420 | MPTeamGameModeChangeRsp | 服务端→客户端 | 无（由 `HandleGameModeChange` 发送） | `status:enum`、`team_id:uint32`、`game_mode:message` |
| 2421 | MPTeamGameModeChangeNotice | 服务端→客户端 | 无（由 `HandleGameModeChange` 发送） | 字段同 2420，推给除发起者外的队员（`mp_room.go:863-869`） |
| 2422 | MPTeamInfoReq | 客户端→服务端 | `HandleTeamInfo`（`mp_room.go:874`） | `team_id:uint32` |
| 2423 | MPTeamInfoRsp | 服务端→客户端 | 无（由 `HandleTeamInfo` 发送） | `status:enum`、`team_detail:message` |
| 2424 | SceneMPBeaconNotice | 服务端→客户端 | 无（由 `sendMPSceneBeaconNotice` 发送） | `status:enum`、`beacons:message`，字典键为 `owner_id`；只发给频道内非队员（`mp_room.go:532-547`） |
| 2430 | MPBeaconCanStartNotice | 服务端→客户端 | 无（由 `SetMemberReady` 发送） | `status:enum`、`team_id:uint32`、`can_start:bool`；有信标时 `team_id` 填 `OwnerID`（`mp_room.go:1341-1359`） |
| 2431 | MPGameStartReq | 客户端→服务端 | `HandleGameStart`（`mp_room.go:1380`） | 无业务字段 |
| 2432 | MPGameStartRsp | 服务端→客户端 | 无（由 `HandleGameStart` 发送） | `status:enum`、`team_id:uint32` |
| 2441 | MPTeamRenameReq | 客户端→服务端 | `HandleTeamRename`（`mp_room.go:897`） | `new_name:string` |
| 2442 | MPTeamRenameRsp | 服务端→客户端 | 无（由 `HandleTeamRename` 发送） | `status:enum`、`new_name:string`、`team_id:uint32` |
| 2443 | MPTeamInviteReq | 客户端→服务端 | `HandleTeamInvite`（`mp_room.go:1119`） | `target_id:uint32` |
| 2444 | MPTeamInviteRsp | 服务端→客户端 | 无（由 `HandleTeamInvite` 发送） | `status:enum` |
| 2445 | MPTeamJoinReq | 客户端→服务端 | `HandleTeamJoin`（`mp_room.go:1156`） | `team_id:uint32`、`character_id:uint32` |
| 2446 | MPTeamJoinRsp | 服务端→客户端 | 无（由 `HandleTeamJoin` 发送） | `status:enum`、`team_detail:message` |
| 2447 | MPTeamQuitReq | 客户端→服务端 | `HandleTeamQuit`（`mp_room.go:1212`） | 无业务字段 |
| 2448 | MPTeamQuitRsp | 服务端→客户端 | 无（由 `HandleTeamQuit` 发送） | `status:enum`、`team_id:uint32` |
| 2449 | MPTeamKickMemberReq | 客户端→服务端 | `HandleTeamKick`（`mp_room.go:1244`） | `target_id:uint32` |
| 2450 | MPTeamKickMemberRsp | 服务端→客户端 | 无（由 `HandleTeamKick` 发送） | `status:enum`、`target_id:uint32` |
| 2451 | MPTeamDismissReq | 客户端→服务端 | `HandleTeamDismiss`（`mp_room.go:1282`） | 无业务字段 |
| 2452 | MPTeamDismissRsp | 服务端→客户端 | 无（由 `HandleTeamDismiss` 发送） | `status:enum` |
| 2453 | MPTeamDismissNotice | 服务端→客户端 | 无（由 `HandleTeamDismiss` / `HandlePlayerDisconnect` 发送） | `status:enum`、`team_id:uint32`（`mp_room.go:1306`、`mp_room.go:681`） |
| 2454 | MPTeamInviteNotice | 服务端→客户端 | 无（由 `HandleTeamInvite` 发送） | `status:enum`、`inviter:uint32`、`team_base:message` |
| 2455 | MPTeamPlayerKickedNotice | 服务端→客户端 | 无（由 `HandleTeamKick` 发送） | `status:enum`、`team_id:uint32` |
| 2456 | PlayerNotInMPTeamNotice | 服务端→客户端 | 无（由 `sendMPNotInTeamNotice` 发送） | `status:enum`、`msg_id:uint32`、`packet_id:uint32`，回填原请求号与包号（`mp_room.go:495-504`） |
| 2458 | MPTeamMemberNotice | 服务端→客户端 | 无（由 `mpMemberNotice` 构造） | `status:enum`、`members:message`；描述符另有 `team_id`，该构造未填（`mp_room.go:333-350`） |
| 2460 | MPTeamRenameNotice | 服务端→客户端 | 无（由 `HandleTeamRename` 发送） | `status:enum`、`team_id:uint32`、`team_name:string` |
| 2462 | PlayerMPGameNotice | 服务端→客户端 | 无（由 `HandleTeamJoin` 发送） | `status:enum`、`m_p_team:message`、`m_p_room:message`、`beacon:message`（`mp_room.go:1194-1207`） |
| 2465 | MPRoomAssignHostNotice | 服务端→客户端 | 无（由 `HandleGameStart` 发送） | `status:enum`、`room_id:uint32`（`mp_room.go:1456-1458`） |
| 2467 | MPRoomDismissNotice | 服务端→客户端 | 无（由 `broadcastMPRoomDismiss` 发送） | `status:enum`、`team_id:uint32`（`mp_room.go:511-516`） |
| 2468 | MPRoomEnterNotice | 服务端→客户端 | 无（由 `HandleGameStart` 发送） | `status:enum`、`room_info:message`、`game_mode_info:message`（`mp_room.go:1459-1464`） |
| 2469 | MPBeaconPlayerReadyReq | 客户端→服务端 | `HandleBeaconReady`（`mp_room.go:1366`） | `team_id:uint32`、`is_ready:bool`；实际读取 `is_ready`（`mp_room.go:1369`） |
| 2470 | MPBeaconPlayerReadyRsp | 服务端→客户端 | 无（由 `HandleBeaconReady` 发送） | `status:enum` |
| 2501 | MPPlayRoomEventReq | 客户端→服务端 | `HandleRoomEvent`（`mp_room.go:1517`） | `events:message[]`，每项含 `event_type`、`player_id` |
| 2502 | MPPlayRoomEventRsp | 服务端→客户端 | 无（由 `HandleRoomEvent` 发送） | `status:enum` |
| 2504 | MPPlayRoomEventNotice | 服务端→客户端 | 无（由 `HandleRoomEvent` 发送） | `status:enum`、`events:message[]`，排除发起者（`mp_room.go:1557-1559`） |
| 2505 | MPPlayRoomReadyReq | 客户端→服务端 | `HandleRoomReady`（`mp_room.go:1496`） | `ready:bool` |
| 2506 | MPPlayRoomReadyRsp | 服务端→客户端 | 无（由 `HandleRoomReady` 发送） | `status:enum` |
| 2514 | MPPlayRoomSettlementNotice | 服务端→客户端 | 无（由 `settleRoom` 发送） | `status:enum`、`rank:message`、`rewards:message[]`、`extraRewards:message[]`；描述符另有 `gameplayId`、`play_mode`、`total_consume_time`，当前载荷未填；计数条目为零值（`mp_room.go:414-442`、`mp_room.go:1601-1609`） |
| 2515 | MPPlayRoomRewardInfoReq | 客户端→服务端 | `HandleRoomRewardInfo`（`mp_room.go:1614`） | 无业务字段 |
| 2516 | MPPlayRoomRewardInfoRsp | 服务端→客户端 | 无（由 `HandleRoomRewardInfo` 发送） | `status:enum`、`score_day_remain:uint32` 等 6 个固定剩余次数（`mp_room.go:1623-1631`） |
| 2517 | MPPlayRoomExitReq | 客户端→服务端 | `HandleRoomExit`（`mp_room.go:1639`） | 无业务字段 |
| 2518 | MPPlayRoomExitRsp | 服务端→客户端 | 无（由 `HandleRoomExit` 发送） | `status:enum`、`team_id:uint32` |
| 2519 | MPPlayRoomExitNotice | 服务端→客户端 | 无（由 `HandleRoomExit` 发送） | `status:enum`、`team_id:uint32`、`player_id:uint32` |
| 2551 | UploadPhotoShareReq | 客户端→服务端 | `HandleUpload`（`photo_share.go:566`） | `file:bytes`、`title:string`、`tag1:string`、`tag2:string`、`tag3:string`、`camera_param:message`、`is_activity:bool` |
| 2552 | UploadPhotoShareRsp | 服务端→客户端 | 无（由 `HandleUpload` 发送） | `status:enum`、`info:message` 为 `PhotoDetailInfo`（`photo_share.go:567-573`、`photo_share.go:643`） |
| 2553 | ChangePhotoShareTitleReq | 客户端→服务端 | `HandleChangeTitle`（`photo_share.go:649`） | `code:int64`、`title:string`、`tag1:string`、`tag2:string` |
| 2554 | ChangePhotoShareTitleRsp | 服务端→客户端 | 无（由 `HandleChangeTitle` 发送） | `status:enum`、`title:string`、`tag1:string`、`tag2:string` |
| 2555 | PhotoShareSearchReq | 客户端→服务端 | `HandleSearch`（`photo_share.go:719`） | `search_type:enum`、`text_type:enum`、`text:string`、`startIndex:uint32`、`endIndex:uint32` |
| 2556 | PhotoShareSearchRsp | 服务端→客户端 | 无（由 `HandleSearch` 发送） | `status:enum`、`photos:message[]`、`totalNum:uint32`、`endIndex:uint32`、`todayUploadLimit:uint32`、`uploadMaxNum:uint32` |
| 2557 | PhotoShareDetailReq | 客户端→服务端 | `HandleDetail`（`photo_share.go:844`） | `code:int64`、`search_type:enum`；实际读取 `code`（`photo_share.go:851`） |
| 2558 | PhotoShareDetailRsp | 服务端→客户端 | 无（由 `HandleDetail` 发送） | `status:enum`、`info:message` 为 `PhotoDetailInfo` |
| 2559 | OperatePhotoShareReq | 客户端→服务端 | `HandleOperate`（`photo_share.go:868`） | `code:int64`、`operate_type:enum`、`activity_id:uint32`；实际读取 `code` 与 `operate_type`（`photo_share.go:878-879`） |
| 2560 | OperatePhotoShareRsp | 服务端→客户端 | 无（由 `HandleOperate` 发送） | `status:enum`、`code:int64` |
| 2561 | PhotoShareCopyFashionDyeReq | 客户端→服务端 | `HandleCopyFashionDye`（`photo_share.go:932`） | `code:int64`、`outfit:message`、`activity_id:uint32`；实际读取 `code` 与 `outfit.dyeSchemes`（`photo_share.go:939-958`） |
| 2562 | PhotoShareCopyFashionDyeRsp | 服务端→客户端 | 无（由 `HandleCopyFashionDye` 发送） | 仅 `status:enum`，成功回 `StatusCode_OK`，方案索引越界回 `StatusCode_BAD_REQ`，照片不存在回 `StatusCode_PS_NOT_EXIST`（`photo_share.go:935`、`photo_share.go:983`） |
| 2563 | PhotoSharePaymentAddUploadGridReq | 客户端→服务端 | `HandleAddUploadGrid`（`photo_share.go:989`） | 无业务字段 |
| 2564 | PhotoSharePaymentAddUploadGridRsp | 服务端→客户端 | 无（由 `HandleAddUploadGrid` 发送） | `status:enum` |

摄影请求经 `photoReq` 用 `DecodeBody(msgID, 0, payload)` 严格解码，失败时各 handler 回 `StatusCode_BAD_REQ` 或 `StatusCode_PS_NOT_EXIST`（`photo_share.go:334-343`）

## 4. 配置表依赖

| 表名 | 主键 | 用途 | 缺失时行为 |
| --- | --- | --- | --- |
| `TeamGameplay.Mode`（`TeamGameplay.bytes`） | `ID`，按 `ModeItems` 展开为 `ModeID` 与 `SubModeID` | `FindTeamMode` 提供 `PlayMode` 与 `GameplayID`，写入 `MPGameModeInfoState`（`gamedata/gamedata.go:1291-1320`、`mp_room.go:790-805`） | 模式 ID 与子模式 ID 均非 0 且查不到时，建队回 `StatusCode_MP_INVALID_TEAM_TYPE`（`mp_room.go:720-725`）；其余路径 `mpModeFor` 返回零值模式信息 |
| `GlobalConfig` | 键 `PhotoWall_Daily_Limit` | `GlobalInt` 读取每日上传上限，缺失或解析失败回退 `DefaultDailyUploadLimit=20`（`photo_share.go:74-78`、`photo_share.go:248-260`、`gamedata/gamedata.go:1184-1194`） | 键值小于等于 0 时也回退 20（`photo_share.go:256-259`）；测试以 `gamedata.Empty()` 覆盖该键（`photo_share_test.go:351-352`） |
| `TeamModeLimits` 回调 | `modeID`、`subModeID` | 按模式返回人数上下限，建队与改模式时写入 `MinMembers` / `MaxMembers`（`mp_room.go:76-78`、`mp_room.go:727-739`、`mp_room.go:857-862`） | 回调为 nil 时建队用 1 与 4；回调返回 0 时分别回退 1 与 4，下限大于上限时把下限压到上限（`mp_room.go:727-739`） |

生产构造 `NewEngine` 只调用 `NewMPManager()` 与 `NewPhotoShareManager()`，源码中未见对 `TeamModeLimits` 赋值（`internal/game/engine.go:125-126`）；该回调在 `mp_room_test.go:679` 中被赋值用于验证上限生效

其他数值来自常量而非配置表：默认上传格 `DefaultUploadMaxNum=50`（`photo_share.go:44`）、每次扩容 `photoGridGrowth=5`（`photo_share.go:49`）、单张照片上限 `MaxPhotoBytes=8*1024*1024`（`photo_share.go:34`）、结算奖励道具 `101` 数量 `100`（`mp_room.go:71-74`）、默认对局时长 `genericRoomDurationSeconds=600`（`internal/game/commerce_generic.go:51`）

## 5. 关键调用链与状态机

### 5.1 建队、邀请、加入、准备与开局

客户端发起 2406 建队后，队长通过 2443 邀请、被邀请者通过 2445 加入；双方经 2469 或 `SetMemberReady` 置准备态，最后由队长发 2431 开局。服务端在 2431 中校验队长、房间占用、人数与全员准备后才建房

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant M as MPManager
    C->>E: 2406 MPTeamCreateReq
    E->>M: HandleTeamCreate
    M-->>C: 2407 MPTeamCreateRsp
    C->>E: 2443 MPTeamInviteReq
    E->>M: HandleTeamInvite
    M-->>C: 2454 MPTeamInviteNotice
    C->>E: 2445 MPTeamJoinReq
    E->>M: HandleTeamJoin
    M-->>C: 2446 / 2458 / 2462
    C->>E: 2469 MPBeaconPlayerReadyReq
    E->>M: SetMemberReady
    M-->>C: 2458 / 2430
    C->>E: 2431 MPGameStartReq
    E->>M: HandleGameStart
    M-->>C: 2432 / 2465 / 2468 / 2304
```

关键节点与依据

| 步骤 | 动作 | 源码位置 |
| --- | --- | --- |
| 1 | 队名去空白、校验空串、超过 32 个 rune 与纯数字；校验模式存在后按回调取人数上下限 | `mp_room.go:698-739` |
| 2 | 持写锁检查玩家不在其他队伍，`nextTeamID.Add(1)` 分配队伍编号，建队并写 `byPID` | `mp_room.go:741-765` |
| 3 | 邀请要求发起者为队长、队伍未满且被邀请者不在其他队伍；回 2444 并推 2454 | `mp_room.go:1123-1151` |
| 4 | 加入写 `Members` 与 `byPID`，同步信标成员表，回 2446 并推 2458、2462 | `mp_room.go:1161-1207` |
| 5 | `SetMemberReady` 在 `Room` 与 `SettledRoom` 均为空时写 `Ready`，有信标时按 `CanStart` 是否翻转决定推 2430 | `mp_room.go:1318-1361` |
| 6 | 开局校验队长身份、`Room` 与 `SettledRoom` 占用、人数下限与上限、全员 `Ready` | `mp_room.go:1382-1422` |
| 7 | `nextRoomID.Add(1)` 分配房间编号，按真实队伍成员初始化 `Room.Members`，信标置 `mpBeaconStarted` | `mp_room.go:1423-1445` |
| 8 | 回 2432，广播 2465，逐人推 2468，最后推 2304 剩余时长 | `mp_room.go:1453-1470` |

### 5.2 信标放置与成员表同步

信标动作只由队长发起，且要求会话所在场景为 `DefaultHubSceneID`。2415 回给发起者，2418 只发给队员，2424 只发给同频道非队员

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant M as MPManager
    participant S as Session
    C->>E: 2414 MPBeaconActionReq
    E->>M: HandleBeaconAction
    M->>M: mpSyncBeaconMembers 与 mpTeamCanStart
    M-->>C: 2415 MPBeaconActionRsp
    M-->>C: 2418 MPTeamBeaconNotice
    M-->>S: 2424 SceneMPBeaconNotice
```

动作分支与写入

| `action` | 前置条件 | 状态与字段写入 | 失败状态 |
| --- | --- | --- | --- |
| `mpBeaconActionPlace` | 队长、主城；`Beacon` 为 nil 时新建；非 nil 且状态非 `mpBeaconStarted` 时刷新坐标、旋转、场景、频道、名称与模式 | `mpBeaconPlaced`，随后 `mpSyncBeaconMembers` 与 `CanStart` 重算（`mp_room.go:973-1008`） | 状态为 `mpBeaconStarted` 时回 `mpBeaconDuplicated`（`mp_room.go:982-988`） |
| `mpBeaconActionMove` | `Beacon` 非 nil 且状态非 `mpBeaconStarted` | 写 `Position` 与 `Rotation`，状态 `mpBeaconMoving`，同步成员表（`mp_room.go:1024-1034`） | 无信标回 `mpBeaconNotExist`，已开局回 `mpBeaconCannotMove`（`mp_room.go:1010-1023`） |
| `mpBeaconActionCallIn` | 同上 | 状态 `mpBeaconCallingIn`，同步成员表（`mp_room.go:1028-1034`） | 同上 |
| `mpBeaconActionRetive` | `Beacon` 非 nil 且队伍成员数为 1 | 清空 `Beacon`，按收回前快照广播 2418 空信标与 2424 墓碑（`mp_room.go:1035-1055`、`mp_room.go:1078-1088`） | 无信标回 `mpBeaconNotExist`，多人回 `mpBeaconCannotRetrieve`（`mp_room.go:1036-1049`） |

成员表 refresh 的触发点包括放置、移动、召集（`mp_room.go:996`、`mp_room.go:1007`、`mp_room.go:1034`）、加入（`mp_room.go:1187`）、退出（`mp_room.go:1232`）、踢人（`mp_room.go:1269`）、准备（`mp_room.go:1336`）、普通成员断线（`mp_room.go:660`）与最后一人退房（`mp_room.go:1678`）。`mpSyncBeaconMembers` 按 `team.Members` 重建映射，值为各成员 `Ready`（`mp_room.go:393-402`）

### 5.3 局内事件、结算、查询与退出

| 步骤 | 触发与条件 | 动作 | 源码位置 |
| --- | --- | --- | --- |
| 1 | 2501 且玩家在 `Room` 或 `SettledRoom` 的成员表中 | 锁内补齐 `player_id`、识别 `GameFinish`，锁外回 2502 并广播 2504 | `mp_room.go:1517-1559` |
| 2 | `finished` 为真且 `alreadySettled` 为假 | 调用 `settleRoom`；已结算时仍广播事件，只抑制发奖 | `mp_room.go:1560-1564`、`mp_room.go:1527-1532` |
| 3 | `room.Settled` 或 `team.settledRooms[room.RoomID]` 为假 | 置两位为真，`team.Room` 置 nil，房间转入 `SettledRoom` | `mp_room.go:1567-1584` |
| 4 | 逐个成员发奖成功 | `GrantItem(pid, 101, 100)` 成功后才写入 2514 的 `rewards` | `mp_room.go:1590-1599` |
| 5 | 2515 查询 | 经 `roomOfLocked` 在 `SettledRoom` 中命中，回固定剩余次数 | `mp_room.go:1473-1492`、`mp_room.go:1614-1632` |
| 6 | 2517 退出 | 删除房间成员、清 `Ready`，最后一人退出时回收房间与 `SettledRoom`、重置全员准备态与信标状态，回 2518 并推 2519 | `mp_room.go:1639-1692` |
| 7 | 房间回收 | 广播 2467；队伍解散、队长断线与最后一人退出共用该广播 | `mp_room.go:511-516`、`mp_room.go:689`、`mp_room.go:1312`、`mp_room.go:1690` |

### 5.4 断线处理

`HandlePlayerDisconnect` 只处理已登记在 `byPID` 的玩家（`mp_room.go:636-645`）

| 断线者 | 队伍与房间处理 | 通知 |
| --- | --- | --- |
| 队长 | `dissolved` 为真，删除全部成员的 `byPID` 并删除 `teams[teamID]`（`mp_room.go:651-656`） | 按解散前快照发 2418 空信标与 2424 墓碑，推 2453，有房间时推 2467（`mp_room.go:682-690`） |
| 普通成员 | 删除本人 `Members` 与 `byPID`，同步信标成员表；从 `Room` 与 `SettledRoom` 删除，成员数为 0 时回收该房间（`mp_room.go:657-675`） | 向剩余成员推 2458，向原成员推 2453，回收房间时推 2467（`mp_room.go:680-690`） |

### 5.5 摄影分享调用链

| 路径 | 入口与回包 | 关键处理 |
| --- | --- | --- |
| 上传 | 2551 → `HandleUpload` → 2552 | 解码请求、`file` 非空、`len(file) <= MaxPhotoBytes`、WebP 魔数、当日配额；`nextCode.Add(1)` 后写盘、构造 `PhotoRecord`、写 KV（`photo_share.go:566-643`） |
| 检索 | 2555 → `HandleSearch` → 2556 | 按 `search_type` 过滤与排序，按 `startIndex`/`endIndex` 分页，成功与失败分支都返回 `todayUploadLimit` 与 `uploadMaxNum`（`photo_share.go:719-838`） |
| 详情 | 2557 → `HandleDetail` → 2558 | `Status == photoAuditError` 且非作者时回 `StatusCode_PS_NOT_EXIST`；`detailMap` 按查看者计算 `likes_status` 与 `favorite_status`（`photo_share.go:844-863`、`photo_share.go:491-529`） |
| 点赞与取消 | 2559 `photoOperateLike` / `photoOperateLikeCancel` → 2560 | 重复点赞回 `StatusCode_PS_LIKE_FAIL`；取消时 `LikesTotal > 0` 才减一（`photo_share.go:888-898`） |
| 收藏与取消 | 2559 `photoOperateFavorite` / `photoOperateFavoriteCancel` → 2560 | 未收藏时新增并加一；取消时 `FavoriteTotal > 0` 才减一（`photo_share.go:899-907`） |
| 删除 | 2559 `photoOperateDelete` → 2560 | 仅作者可删，清 `photos`、`likes` 与各玩家的 `favorites` 条目，`os.Remove` 磁盘文件后保存（`photo_share.go:908-921`） |
| 染色抄作业 | 2561 → `HandleCopyFashionDye` → 2562 | 先校验 `outfit.dyeSchemes` 的方案索引，再对目标照片 `DyeDownloadTotal++` 并把颜色写入 `Schemes`，同一方案的未保存颜色同时清空（`photo_share.go:932-984`） |
| 扩容 | 2563 → `HandleAddUploadGrid` → 2564 | `extraGrids[pid] += photoGridGrowth`，保存后回 `StatusCode_OK`（`photo_share.go:989-996`） |

检索排序口径：`HandleSearch` 先把全部记录按 `UploadTime` 降序、`UploadTime` 相同时按 `Code` 降序排列（`photo_share.go:748-753`）；`photoSearchTotal` 与 `photoSearchActivityRank` 随后再按 `LikesTotal` 降序重排（`photo_share.go:767-771`、`photo_share.go:795-799`）

## 6. 并发、锁顺序与不变量

### 6.1 锁对象

| 锁 | 保护对象 | 依据 |
| --- | --- | --- |
| `MPManager.mu` | `teams`、`byPID`，以及 handler 临界区内的 `MPTeam`、`MPBeaconState`、`MPRoomState` 可变字段 | 写锁入口见 `mp_room.go:741`、`mp_room.go:952`、`mp_room.go:1319`、`mp_room.go:1382`、`mp_room.go:1567`、`mp_room.go:1641`；读锁入口见 `mp_room.go:621`、`mp_room.go:877`、`mp_room.go:1104`、`mp_room.go:1616`、`mp_room.go:1771` |
| `PhotoShareManager.mu` | `photos`、`dailyUploads`、`extraGrids`、`likes`、`favorites` | 写锁见 `photo_share.go:596`、`photo_share.go:657`、`photo_share.go:880`、`photo_share.go:963`、`photo_share.go:991`、`photo_share.go:1002`；读锁见 `photo_share.go:271`、`photo_share.go:290`、`photo_share.go:742`、`photo_share.go:852` |
| `Engine.sessionsMu` | `onlineByPID` 会话索引 | `BindMPSession` 写锁见 `mp_room.go:470-472` |

`nextCode` 为 `atomic.Int64`（`photo_share.go:133`），`nextTeamID` / `nextRoomID` 为 `atomic.Uint32`（`mp_room.go:154-155`），三者的自增不经过上述两把锁

### 6.2 锁顺序与临界区

| 顺序 | 操作 | 位置 |
| --- | --- | --- |
| 1 | `mp.mu.Lock()` → 读取队伍快照与成员编号 → 解锁 → 再发网络帧 | `mp_room.go:1382-1470`、`mp_room.go:1520-1559`、`mp_room.go:1641-1682` |
| 2 | `mp.mu.Lock()` → 置结算标记与账本 → 解锁 → 逐个 `GrantItem` → 发 2514 | `mp_room.go:1567-1609` |
| 3 | `mp.mu.Lock()` → 删队伍与索引 → 解锁 → 按解散前快照广播撤除 | `mp_room.go:1284-1313`、`mp_room.go:640-690` |
| 4 | `m.mu.Lock()` → 校验配额 → 写盘、写元数据与配额 → `save()` → 解锁 | `photo_share.go:596-643` |
| 5 | `m.mu.RLock()` → 构造 `all` 与分页 → 解锁由 `defer` 完成 → 回 2556 | `photo_share.go:742-838` |

`HandleRoomEvent` 与 `settleRoom` 都把网络写移到解锁之后，注释记录的目的是避免慢客户端阻塞房间（`mp_room.go:1534-1536`、`mp_room.go:1587-1589`）

`uploadMaxNum` 内部自行加读锁，调用点不得已持有 `m.mu`；持锁路径改用 `uploadMaxNumLocked`（`photo_share.go:284-300`、`photo_share.go:837`）。`load` 与 `save` 同样要求调用方持写锁或处于初始化阶段（`photo_share.go:162-165`、`photo_share.go:221-224`）

### 6.3 去重与幂等

| 机制 | 实现 | 依据 |
| --- | --- | --- |
| 通知按会话去重 | `sendMPNotices` 用 `seen[sess.ID()]` 跳过同一会话的重复投递 | `mp_room.go:475-488` |
| 结算账本 | `team.settledRooms[room.RoomID]` 与 `room.Settled` 双重判断，同一房间编号只进入一次发奖流程 | `mp_room.go:143-145`、`mp_room.go:1569-1579` |
| 重复开局拦截 | `team.Room != nil || team.SettledRoom != nil` 时回 `StatusCode_FAIL` | `mp_room.go:1395-1404` |
| 点赞与收藏去重 | `likes[code][pid]` 与 `favorites[pid][code]` 为布尔集合，重复操作不累加计数 | `photo_share.go:450-486`、`photo_share.go:888-907` |
| 队伍索引一致性 | `byPID` 与 `teams` 在建队、加入、退出、踢人、解散与断线路径中同步增删 | `mp_room.go:761-762`、`mp_room.go:1185-1186`、`mp_room.go:1230-1231`、`mp_room.go:1267-1268`、`mp_room.go:1300-1303`、`mp_room.go:653-659` |

### 6.4 不变量

| 不变量 | 成立条件 |
| --- | --- |
| 同一玩家只加入一支 MP 队伍 | 建队与加入前检查 `byPID`（`mp_room.go:742-748`、`mp_room.go:1162-1168`） |
| 2418 与 2424 受众互斥 | 2418 只发 `teamMemberPIDs`，2424 跳过队员与发起者（`mp_room.go:523-547`、`mp_room.go:1093-1098`） |
| 结算房间只发奖一次 | 账本与房间标记同时置位后才 `GrantItem`（`mp_room.go:1574-1599`） |
| 房间回收后队伍可再次开局 | 最后一人退出时 `Room` 与 `SettledRoom` 同时置 nil，并重置全员 `Ready`（`mp_room.go:1662-1680`） |
| 照片码递增且跳过已用码 | `nextCode.Add(1)`，加载时取快照值与最大照片码加一中的较大者（`photo_share.go:607`、`photo_share.go:192-218`） |
| 磁盘文件与记录同增同删 | 上传成功写文件后写记录，删除记录后 `os.Remove`（`photo_share.go:613-639`、`photo_share.go:913-919`） |

## 7. 关联测试与验收命令

测试文件：`internal/game/mp_room_test.go`（`package game_test`，`net.Pipe` 构造会话并直调 handler，见 `mp_room_test.go:51-76`）、`internal/game/photo_share_test.go`（`package game`，临时 SQLite 与 `t.TempDir()`，见 `photo_share_test.go:38-65`）、`internal/game/r3_mp_test.go`（复用 MP 测试辅助，见 `r3_mp_test.go:1-6`）、`internal/game/r3_generic_test.go`

| 测试函数 | 验证内容 | 命令 |
| --- | --- | --- |
| `TestMPTeamCreateAndValidation` | 2406 空队名回 `StatusCode_MP_TEAM_NAME_EMPTY`，合法建队回 `team_detail.base` 当前人数 1、上限 4（`mp_room_test.go:259-293`） | `go test ./internal/game -run TestMPTeamCreateAndValidation -count=1` |
| `TestMPInviteJoinReadyAndStart` | 邀请 2443、加入 2445、未准备开局回 `StatusCode_MP_TEAM_NOT_READY`、全员准备后开局并收到 2465 与 2468（`mp_room_test.go:295-364`） | `go test ./internal/game -run TestMPInviteJoinReadyAndStart -count=1` |
| `TestMPBeaconActionsAndChannelQuery` | 2414 放置、移动、收回的状态变化，以及 2424 按频道过滤（`mp_room_test.go:366-415`） | `go test ./internal/game -run TestMPBeaconActionsAndChannelQuery -count=1` |
| `TestMPRoomEventSettlementAndExit` | 2501 事件补 `player_id`、2514 结算、2515 查询、2517 退出与 2519 通知（`mp_room_test.go:417-490`） | `go test ./internal/game -run TestMPRoomEventSettlementAndExit -count=1` |
| `TestMPNotInTeamAndQuitDismiss` | 未入队退队回 `StatusCode_MP_NOT_IN_TEAM`、队长不能退队、解散后 2453（`mp_room_test.go:492-531`） | `go test ./internal/game -run TestMPNotInTeamAndQuitDismiss -count=1` |
| `TestMPConcurrentReady` | 4 个并发 `SetMemberReady` 调用（`mp_room_test.go:533-546`） | `go test ./internal/game -run TestMPConcurrentReady -count=1` |
| `TestMPRoomSettlementGrantsItems` | 2514 真正发放道具 101×100，重复 GameFinish 不重复发奖（`mp_room_test.go:569-643`） | `go test ./internal/game -run TestMPRoomSettlementGrantsItems -count=1` |
| `TestMPRoomExitReclaimsEmptyRoom` | 最后一人退房后再次退房回 `StatusCode_MP_PLAYER_NOT_IN_ROOM`（`mp_room_test.go:648-670`） | `go test ./internal/game -run TestMPRoomExitReclaimsEmptyRoom -count=1` |
| `TestMPTeamModeLimitsApplied` | `TeamModeLimits` 回调把上限改为 2，第 3 人加入回 `StatusCode_MP_TEAM_FULL`（`mp_room_test.go:675-709`） | `go test ./internal/game -run TestMPTeamModeLimitsApplied -count=1` |
| `TestMPBeaconPlaceFillsMembersAndRefreshes` | 放置写入全量成员表，重复 PLACE 刷新坐标与 `can_start`（`mp_room_test.go:721-791`） | `go test ./internal/game -run TestMPBeaconPlaceFillsMembersAndRefreshes -count=1` |
| `TestMPBeaconNoticesUseDisjointAudiences` | 队员各收 1 次 2418、0 次 2424；频道非队员相反（`mp_room_test.go:796-837`） | `go test ./internal/game -run TestMPBeaconNoticesUseDisjointAudiences -count=1` |
| `TestMPBeaconMemberListFollowsRoster` | 信标成员表随加入、准备、退出刷新（`mp_room_test.go:842-906`） | `go test ./internal/game -run TestMPBeaconMemberListFollowsRoster -count=1` |
| `TestMPTeamDismissRemovesSceneBeacon` | 解散队伍后 2418 清空、2424 发墓碑，频道查询为空（`mp_room_test.go:911-960`） | `go test ./internal/game -run TestMPTeamDismissRemovesSceneBeacon -count=1` |
| `TestMPLeaderDisconnectRemovesSceneBeacon` | 队长断线解散队伍后同样撤除信标（`mp_room_test.go:965-1010`） | `go test ./internal/game -run TestMPLeaderDisconnectRemovesSceneBeacon -count=1` |
| `TestR3MPNotInTeamNotice` | 2456 回填 `msg_id=2447` 与 `packet_id=1`（`r3_mp_test.go:15-32`） | `go test ./internal/game -run TestR3MPNotInTeamNotice -count=1` |
| `TestR3MPBeaconNoticeKeysUseOwner` | 2424 字典键为 `owner_id`，2430 `team_id` 等于 `owner_id`（`r3_mp_test.go:34-90`） | `go test ./internal/game -run TestR3MPBeaconNoticeKeysUseOwner -count=1` |
| `TestR3MPRoomDismissOnTeamDismiss` | 解散时原队员收到 2453 与 2467（`r3_mp_test.go:92-140`） | `go test ./internal/game -run TestR3MPRoomDismissOnTeamDismiss -count=1` |
| `TestR3MPRoomDismissOnLastExit` | 最后一人退房后其他成员收到 2467（`r3_mp_test.go:142-186`） | `go test ./internal/game -run TestR3MPRoomDismissOnLastExit -count=1` |
| `TestPhotoShareUploadAndValidation` | 非 WebP 与短载荷回 `StatusCode_BAD_REQ`，合法上传落盘并从 KV 恢复元数据（`photo_share_test.go:134-189`） | `go test ./internal/game -run TestPhotoShareUploadAndValidation -count=1` |
| `TestPhotoShareChangeTitlePermission` | 作者可改标题标签，非作者改动不生效（`photo_share_test.go:191-226`） | `go test ./internal/game -run TestPhotoShareChangeTitlePermission -count=1` |
| `TestPhotoShareSearchPaging` | 2556 分页条数、`totalNum` 与预览条目状态（`photo_share_test.go:228-275`） | `go test ./internal/game -run TestPhotoShareSearchPaging -count=1` |
| `TestPhotoShareOperateAndDye` | 点赞、收藏、详情状态、两次染色加二、删除磁盘文件与扩容五格（`photo_share_test.go:277-346`） | `go test ./internal/game -run TestPhotoShareOperateAndDye -count=1` |
| `TestPhotoShareDailyLimitAndReset` | 每日配额随上传减少，`ResetPhotoQuota` 与 `ResetDailyQuota(0)` 重置（`photo_share_test.go:348-407`） | `go test ./internal/game -run TestPhotoShareDailyLimitAndReset -count=1` |
| `TestPhotoShareWebPRawStorage` | 落盘字节与原始上传一致，`weaponId` 与 `badge` 取默认值（`photo_share_test.go:409-442`） | `go test ./internal/game -run TestPhotoShareWebPRawStorage -count=1` |
| `TestPhotoSearchTodayUploadLimitConsistency` | 2556 成功与失败分支返回相同的 `todayUploadLimit`（`photo_share_test.go:447-482`） | `go test ./internal/game -run TestPhotoSearchTodayUploadLimitConsistency -count=1` |
| `TestPhotoShareUploadUsesPlayerHead` | 上传使用玩家头像，头像为 0 回退 9005（`photo_share_test.go:487-529`） | `go test ./internal/game -run TestPhotoShareUploadUsesPlayerHead -count=1` |
| `TestPhotoShareCopyFashionDyePersistsScheme` | 2561 携带的染色方案落库，越界方案索引回 `StatusCode_BAD_REQ` 且不计入抄作业次数 | `go test ./internal/game -run TestPhotoShareCopyFashionDyePersistsScheme -count=1` |
| `TestR3Generic2304DurationIntValue` | 2304 `Params[0].int_value` 与 `gid=1` 在严格描述符下可读（`r3_generic_test.go:132-151`） | `go test ./internal/game -run TestR3Generic2304DurationIntValue -count=1` |
| `TestR3Generic2306ReadyBoolValue` | 2306 `Params[0].bool_value` 与 `gid=3` 在严格描述符下可读（`r3_generic_test.go:156-185`） | `go test ./internal/game -run TestR3Generic2306ReadyBoolValue -count=1` |
| `TestR3Generic2304DurationPushFrame` | `PushGenericDurationNotice` 真的发出可严格解码的 2304 帧（`r3_generic_test.go:278-337`） | `go test ./internal/game -run TestR3Generic2304DurationPushFrame -count=1` |
| `TestR3Generic2304DurationRemainSeconds` | 剩余秒数在部分经过、超时、未来开始与空房间四个边界的取值（`r3_generic_test.go:342-361`） | `go test ./internal/game -run TestR3Generic2304DurationRemainSeconds -count=1` |

补充验收命令

| 命令 | 用途 |
| --- | --- |
| `go test ./internal/game -run 'TestMP' -count=1` | 运行 MP 域全部顶层测试 |
| `go test ./internal/game -run 'TestR3MP' -count=1` | 运行 MP 通知回归测试 |
| `go test ./internal/game -run 'TestPhoto' -count=1` | 运行摄影分享全部测试 |
| `go test ./internal/game -run 'TestMP\|TestPhoto\|TestR3MP\|TestR3Generic2304\|TestR3Generic2306' -race -count=1` | 在竞态检测下运行相关测试 |

测试使用系统分配的管道与临时目录（`mp_room_test.go:202-205`、`photo_share_test.go:38-56`），无需固定端口或外部服务
