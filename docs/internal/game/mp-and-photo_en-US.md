# Multiplayer Lobby and Photo Share

> Source files: `internal/game/mp_room.go`, `internal/game/photo_share.go`
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

This module implements the server-side flows for multiplayer teams, beacons, rooms, and photo share

## 1. Module Positioning and Responsibility Boundaries

### 1.1 Scope of Responsibility

| Responsibility | Implementation Location | Notes |
| --- | --- | --- |
| Multiplayer team lifecycle | `internal/game/mp_room.go:695-1314` | Team creation, character swap, mode change, team query, rename, invite, join, quit, kick, and disband; state is held in the in-process maps of `MPManager` |
| Beacon state machine and channel query | `mp_room.go:935-1115` | Placement, movement, call-in, retrieval, member roster sync, and the channel query used by 1016 to fill `m_p_beacons` |
| Readiness, game start, and room state machine | `mp_room.go:1316-1471`, `mp_room.go:1496-1513` | Team readiness, room creation at game start, and room readiness; a room ID is allocated at game start |
| In-game events, settlement, and room exit | `mp_room.go:1517-1692` | Event broadcast, automatic GameFinish settlement and reward granting, reward queries, and exit reclaim |
| Disconnect cleanup and notification fan-out | `mp_room.go:455-567`, `mp_room.go:631-691` | Targeted delivery of notices such as 2458/2430/2415/2418/2424/2467 by player ID |
| Generic response construction and push | `mp_room.go:1694-1810` | Builds the 2304 duration and 2306 readiness payloads, and pushes 2304 from the game-start and in-game-event paths |
| Photo share 2551-2564 | `internal/game/photo_share.go:563-1010` | WebP upload to disk, search pagination, detail, interactions, copy dye scheme persistence and count, and upload-grid expansion |

### 1.2 Scope of Non-Responsibility

| Item Not Handled | Basis |
| --- | --- |
| Does not write multiplayer team or room state to a file or database | `NewMPManager` constructs only two maps in memory (`mp_room.go:161-166`); no `store` write path appears in `mp_room.go`, and room reclaim only sets pointers to `nil` (`mp_room.go:664`, `mp_room.go:1581`, `mp_room.go:1665`) |
| Does not handle TCP frames, session binding, or codecs | Notifications get a session through `getOnlineSession` and then call `SendJSON` (`mp_room.go:455-462`); the registration entry `BindMPSession` only writes the engine index (`mp_room.go:466-473`) |
| Does not handle opcode dispatch | Dispatch is done in the `switch` at `internal/game/engine.go:960-1013`; this module only provides handlers |
| Does not encode photo content or transform images | Uploaded bytes are written verbatim to `photoPath` through `os.WriteFile` (`photo_share.go:613`, `photo_share.go:244-246`); no decode or flip path appears in the source |
| Does not decide photo audit outcomes | On upload, `Status` is set to the fixed value `photoAuditSuccess` (`photo_share.go:636`); `AuditStatus_ERROR` is used only for visibility checks when reading details (`photo_share.go:855`) |

### 1.3 Boundaries with Adjacent Modules

| Adjacent Module | Boundary | Source Basis |
| --- | --- | --- |
| `internal/protocol` | MP requests are decoded with `decodeReqMap` into `map[string]any`; photo requests are decoded with `photoReq` into `*dynamicpb.Message` | `internal/game/engine.go:1093-1107`, `photo_share.go:334-343` |
| `internal/gamedata` | Mode information comes from `FindTeamMode`; the daily upload limit comes from `GlobalInt` | `mp_room.go:782-805`, `photo_share.go:248-260`, `internal/gamedata/gamedata.go:1277-1289`, `internal/gamedata/gamedata.go:1184-1194` |
| `internal/store` | Photo metadata and interaction state go through `ArchiveKVStore`; MP settlement rewards go through `GrantItem`, and player briefs go through `GetPlayer` | `photo_share.go:130`, `photo_share.go:165-239`, `mp_room.go:1595`, `mp_room.go:297-309` |
| `internal/netx` | Notifications go through the session's `SendJSON(msgID, packetID, body)`, deduplicated by `sess.ID()` | `mp_room.go:475-488`, `mp_room.go:459-461` |
| Scene domain | Beacon notices for non-members in the channel come from `e.scenes.Peers`; the hub check uses `DefaultHubSceneID` | `mp_room.go:540-546`, `mp_room.go:945`, `internal/game/scene.go:27` |

## 2. Core Data Structures and Persistence

`MPBeacon` and `MPRoom` correspond to the source types `MPBeaconState` and `MPRoomState`; the tables below use the source type names.

### 2.1 `MPManager` (`mp_room.go:150-157`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `mu` | `sync.RWMutex` | 151 | Protects `teams`, `byPID`, and the mutable fields within a team |
| `teams` | `map[uint32]*MPTeam` | 152 | Index from team ID to team |
| `byPID` | `map[uint32]uint32` | 153 | Index from player ID to team ID |
| `nextTeamID` | `atomic.Uint32` | 154 | Team ID allocator; `Add(1)` at `mp_room.go:749` |
| `nextRoomID` | `atomic.Uint32` | 155 | Room ID allocator; `Add(1)` at `mp_room.go:1424` |
| `TeamModeLimits` | `TeamModeLimits` | 156 | Callback for member-count lower and upper bounds; type defined at `mp_room.go:78`; not assigned in the production constructor, test assignment at `mp_room_test.go:679` |

Six fields in total. `NewMPManager` initializes only `teams` and `byPID` (`mp_room.go:161-166`)

### 2.2 `MPTeam` (`mp_room.go:130-146`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `TeamID` | `uint32` | 131 | Allocated by `nextTeamID.Add(1)` |
| `Name` | `string` | 132 | `TrimSpace` applied at team creation; length checked with `utf8.RuneCountInString` (`mp_room.go:698-716`) |
| `LeaderID` | `uint32` | 133 | Leader's player ID |
| `ModeInfo` | `MPGameModeInfoState` | 134 | Current gameplay mode |
| `MinMembers` | `uint32` | 135 | Minimum member count for game start |
| `MaxMembers` | `uint32` | 136 | Maximum member count for invites and joins |
| `Members` | `map[uint32]*MPMember` | 137 | Actual member roster, including members who are not ready |
| `Beacon` | `*MPBeaconState` | 138 | Team beacon; set to `nil` after retrieval |
| `Room` | `*MPRoomState` | 139 | In-progress gameplay room |
| `SettledRoom` | `*MPRoomState` | 142 | Most recently settled room, for continued queries via 2515 and 2517 |
| `settledRooms` | `map[uint32]bool` | 145 | Settlement ledger keyed by room ID |

Eleven fields in total. `MPMember` contains `PlayerID`, `CharID`, and `Ready` (`mp_room.go:82-86`); `MPGameModeInfoState` contains `ModeID`, `SubModeID`, `GameMode`, and `GameplayID` (`mp_room.go:90-95`)

### 2.3 `MPBeaconState` (`mp_room.go:99-112`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `BeaconID` | `uint32` | 100 | Declared in the source only; no assignment or read was found |
| `OwnerID` | `uint32` | 101 | Equals the placer's player ID and is also the dictionary key for 2424 |
| `TeamID` | `uint32` | 102 | Owning team |
| `Name` | `string` | 103 | Snapshot taken from `team.Name` |
| `Status` | `uint32` | 104 | Values range from `mpBeaconUnplaced` to `mpBeaconStarted` (`mp_room.go:58-62`) |
| `Position` | `ScenePos` | 105 | Fixed-point coordinates |
| `Rotation` | `SceneRot` | 106 | Rotation |
| `SceneID` | `uint32` | 107 | Scene containing the beacon |
| `ChannelID` | `uint32` | 108 | Channel containing the beacon |
| `ModeInfo` | `MPGameModeInfoState` | 109 | Mode snapshot |
| `Members` | `map[uint32]bool` | 110 | Full snapshot from player ID to readiness state |
| `CanStart` | `bool` | 111 | Snapshot of the game-start condition |

Twelve fields in total

### 2.4 `MPRoomState` (`mp_room.go:116-126`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `RoomID` | `uint32` | 117 | Allocated by `nextRoomID.Add(1)` |
| `TeamID` | `uint32` | 118 | Owning team |
| `HostID` | `uint32` | 119 | Game-start requester |
| `GameplayID` | `uint32` | 120 | Taken from `ModeInfo.GameplayID` |
| `PlayMode` | `int32` | 121 | Taken from `ModeInfo.GameMode` |
| `ModeInfo` | `MPGameModeInfoState` | 122 | Mode snapshot |
| `Members` | `map[uint32]bool` | 123 | Player ID to room readiness state within the room |
| `StartTime` | `int64` | 124 | `time.Now().UnixMilli()`, a 13-digit Unix millisecond value (`mp_room.go:1430`) |
| `Settled` | `bool` | 125 | Settlement flag |

Nine fields in total

### 2.5 `PhotoShareManager` (`photo_share.go:128-138`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `mu` | `sync.RWMutex` | 127 | Protects the map fields below |
| `store` | `store.ArchiveKVStore` | 128 | Persistence backend |
| `photoDir` | `string` | 129 | Photo binary directory; falls back to `data/photo` when empty (`photo_share.go:144-146`) |
| `photos` | `map[int64]*PhotoRecord` | 130 | Photo code to metadata |
| `nextCode` | `atomic.Int64` | 131 | Photo code allocator; initialized with `UnixMilli` at construction (`photo_share.go:156`) |
| `dailyUploads` | `map[uint32]photoDailyQuota` | 132 | Player's upload count for the day |
| `extraGrids` | `map[uint32]uint32` | 133 | Extra grid count added by the 2563 expansion |
| `likes` | `map[int64]map[uint32]bool` | 134 | Photo code to players who liked it |
| `favorites` | `map[uint32]map[int64]bool` | 135 | Player to favorited photo codes |

Nine fields in total. `NewPhotoShareManager` calls `load` after construction (`photo_share.go:143-160`)

### 2.6 `PhotoRecord` (`photo_share.go:91-111`)

| Field | Type | Line | Notes |
| --- | --- | --- | --- |
| `Code` | `int64` | 90 | Photo code |
| `PlayerID` | `uint32` | 91 | Author's player ID |
| `PlayerName` | `string` | 92 | Author's name |
| `Head` | `uint32` | 93 | Avatar ID at upload time |
| `Title` | `string` | 94 | Title |
| `Tag1` | `string` | 95 | First tag |
| `Tag2` | `string` | 96 | Second tag |
| `Tag3` | `string` | 97 | Third tag |
| `UploadTime` | `int64` | 98 | `time.Now().Unix()`, a 10-digit Unix second value (`photo_share.go:630`) |
| `LikesTotal` | `uint32` | 99 | Total likes |
| `FavoriteTotal` | `uint32` | 100 | Total favorites |
| `DyeDownloadTotal` | `uint32` | 101 | Copy dye scheme count |
| `CameraParam` | `json.RawMessage` | 102 | Camera parameter JSON; an empty value is filled with `{}` (`photo_share.go:198-200`) |
| `CharacterID` | `uint32` | 103 | Currently active character ID |
| `OutfitIDs` | `[]uint32` | 104 | Outfit ID list; an empty value is filled with an empty slice (`photo_share.go:204-206`) |
| `Outfits` | `json.RawMessage` | 105 | Outfit JSON; an empty value is filled with `[]` (`photo_share.go:201-203`) |
| `ActivityID` | `uint32` | 106 | Written as 1 when `is_activity` is true (`photo_share.go:617-620`) |
| `Status` | `int32` | 107 | Audit state; set to the fixed value `photoAuditSuccess` on upload |
| `FilePath` | `string` | 108 | Binary file path on disk |

Nineteen fields in total

### 2.7 Persistence

| Data | Persistence Location | Basis |
| --- | --- | --- |
| `MPManager` and team, beacon, and room state | Not persisted; in-process maps; empty after a service restart | `mp_room.go:161-166`, `mp_room.go:741-765`, `mp_room.go:1423-1442` |
| Photo metadata and interaction state | One `photoShareState` JSON in `player_kv(namespace="photo_share", key="all")` | `photo_share.go:46-48`, `photo_share.go:116-123`, `photo_share.go:224-239` |
| Photo binary | `photoDir/<code>.webp`, permissions `0644` | `photo_share.go:244-246`, `photo_share.go:609-616` |
| Daily quota `photoDailyQuota` | Written to KV with `photoShareState.DailyUploads` | `photo_share.go:83-86`, `photo_share.go:231`, `photo_share.go:598-641` |
| Photo code recovery | `max(nextCode, st.NextCode, max photo code + 1)` | `photo_share.go:192-218` |

`load` and `save` calling conventions are described at `photo_share.go:162-165` and `photo_share.go:221-224`

## 3. Protocol and Entry-Point Inventory

`Req` messages are dispatched by `engine.go:960-1013`, while `Rsp` and `Notice` messages are sent directly by the handlers below

| MsgID | Message Name | Direction | Handler | Core Fields and Units |
| --- | --- | --- | --- | --- |
| 2304 | GenericGameBRsp | Server → Client | None (constructed by `GenericDurationRspBody`) | `generic_msg_id:uint32=1`; `params[0].int_value` is the remaining seconds (`mp_room.go:1699-1704`, `mp_room.go:1741-1747`) |
| 2306 | GenericSceneARsp | Server → Client | None (constructed by `GenericReadyRspBody`) | `generic_msg_id:uint32=3`; `params[0].bool_value` is the readiness state (`mp_room.go:1711-1716`, `mp_room.go:1754-1760`) |
| 2406 | MPTeamCreateReq | Client → Server | `HandleTeamCreate` (`mp_room.go:695`) | `team_name:string`, `mode_id:uint32`, `sub_mode_id:uint32`, `character_id:uint32` |
| 2407 | MPTeamCreateRsp | Server → Client | None (sent by `HandleTeamCreate`) | `status:enum`, `team_detail:message`; an empty team name, a name longer than 32 runes, and an all-digit name each return the corresponding status (`mp_room.go:699-716`) |
| 2412 | MPSwapCharacterReq | Client → Server | `HandleSwapCharacter` (`mp_room.go:809`) | `character_id:uint32` |
| 2413 | MPSwapCharacterRsp | Server → Client | None (sent by `HandleSwapCharacter`) | `status:enum`, `new_info:message` |
| 2414 | MPBeaconActionReq | Client → Server | `HandleBeaconAction` (`mp_room.go:940`) | `action:enum` (PLACE/MOVE/RETIVE/CALL_IN), `position:message`, `rotation:message`; the scene must be `DefaultHubSceneID` (`mp_room.go:945`) |
| 2415 | MPBeaconActionRsp | Server → Client | None (sent by `HandleBeaconAction`) | `status:enum`, `beacon:message`, `team_id:uint32` (`mp_room.go:1073-1077`) |
| 2418 | MPTeamBeaconNotice | Server → Client | None (sent by `sendMPTeamBeaconNotice`) | `status:enum`, `beacon:message`, `team_id:uint32`; sent only to team members (`mp_room.go:523-525`) |
| 2419 | MPTeamGameModeChangeReq | Client → Server | `HandleGameModeChange` (`mp_room.go:833`) | `mode_id:uint32`, `sub_mode_id:uint32` |
| 2420 | MPTeamGameModeChangeRsp | Server → Client | None (sent by `HandleGameModeChange`) | `status:enum`, `team_id:uint32`, `game_mode:message` |
| 2421 | MPTeamGameModeChangeNotice | Server → Client | None (sent by `HandleGameModeChange`) | Same fields as 2420, pushed to team members other than the requester (`mp_room.go:863-869`) |
| 2422 | MPTeamInfoReq | Client → Server | `HandleTeamInfo` (`mp_room.go:874`) | `team_id:uint32` |
| 2423 | MPTeamInfoRsp | Server → Client | None (sent by `HandleTeamInfo`) | `status:enum`, `team_detail:message` |
| 2424 | SceneMPBeaconNotice | Server → Client | None (sent by `sendMPSceneBeaconNotice`) | `status:enum`, `beacons:message` with `owner_id` as the dictionary key; sent only to non-members in the channel (`mp_room.go:532-547`) |
| 2430 | MPBeaconCanStartNotice | Server → Client | None (sent by `SetMemberReady`) | `status:enum`, `team_id:uint32`, `can_start:bool`; when a beacon exists, `team_id` is filled with `OwnerID` (`mp_room.go:1341-1359`) |
| 2431 | MPGameStartReq | Client → Server | `HandleGameStart` (`mp_room.go:1380`) | No business fields |
| 2432 | MPGameStartRsp | Server → Client | None (sent by `HandleGameStart`) | `status:enum`, `team_id:uint32` |
| 2441 | MPTeamRenameReq | Client → Server | `HandleTeamRename` (`mp_room.go:897`) | `new_name:string` |
| 2442 | MPTeamRenameRsp | Server → Client | None (sent by `HandleTeamRename`) | `status:enum`, `new_name:string`, `team_id:uint32` |
| 2443 | MPTeamInviteReq | Client → Server | `HandleTeamInvite` (`mp_room.go:1119`) | `target_id:uint32` |
| 2444 | MPTeamInviteRsp | Server → Client | None (sent by `HandleTeamInvite`) | `status:enum` |
| 2445 | MPTeamJoinReq | Client → Server | `HandleTeamJoin` (`mp_room.go:1156`) | `team_id:uint32`, `character_id:uint32` |
| 2446 | MPTeamJoinRsp | Server → Client | None (sent by `HandleTeamJoin`) | `status:enum`, `team_detail:message` |
| 2447 | MPTeamQuitReq | Client → Server | `HandleTeamQuit` (`mp_room.go:1212`) | No business fields |
| 2448 | MPTeamQuitRsp | Server → Client | None (sent by `HandleTeamQuit`) | `status:enum`, `team_id:uint32` |
| 2449 | MPTeamKickMemberReq | Client → Server | `HandleTeamKick` (`mp_room.go:1244`) | `target_id:uint32` |
| 2450 | MPTeamKickMemberRsp | Server → Client | None (sent by `HandleTeamKick`) | `status:enum`, `target_id:uint32` |
| 2451 | MPTeamDismissReq | Client → Server | `HandleTeamDismiss` (`mp_room.go:1282`) | No business fields |
| 2452 | MPTeamDismissRsp | Server → Client | None (sent by `HandleTeamDismiss`) | `status:enum` |
| 2453 | MPTeamDismissNotice | Server → Client | None (sent by `HandleTeamDismiss` / `HandlePlayerDisconnect`) | `status:enum`, `team_id:uint32` (`mp_room.go:1306`, `mp_room.go:681`) |
| 2454 | MPTeamInviteNotice | Server → Client | None (sent by `HandleTeamInvite`) | `status:enum`, `inviter:uint32`, `team_base:message` |
| 2455 | MPTeamPlayerKickedNotice | Server → Client | None (sent by `HandleTeamKick`) | `status:enum`, `team_id:uint32` |
| 2456 | PlayerNotInMPTeamNotice | Server → Client | None (sent by `sendMPNotInTeamNotice`) | `status:enum`, `msg_id:uint32`, `packet_id:uint32`, filled with the original request ID and packet ID (`mp_room.go:495-504`) |
| 2458 | MPTeamMemberNotice | Server → Client | None (constructed by `mpMemberNotice`) | `status:enum`, `members:message`; the descriptor also has `team_id`, which this construction does not fill (`mp_room.go:333-350`) |
| 2460 | MPTeamRenameNotice | Server → Client | None (sent by `HandleTeamRename`) | `status:enum`, `team_id:uint32`, `team_name:string` |
| 2462 | PlayerMPGameNotice | Server → Client | None (sent by `HandleTeamJoin`) | `status:enum`, `m_p_team:message`, `m_p_room:message`, `beacon:message` (`mp_room.go:1194-1207`) |
| 2465 | MPRoomAssignHostNotice | Server → Client | None (sent by `HandleGameStart`) | `status:enum`, `room_id:uint32` (`mp_room.go:1456-1458`) |
| 2467 | MPRoomDismissNotice | Server → Client | None (sent by `broadcastMPRoomDismiss`) | `status:enum`, `team_id:uint32` (`mp_room.go:511-516`) |
| 2468 | MPRoomEnterNotice | Server → Client | None (sent by `HandleGameStart`) | `status:enum`, `room_info:message`, `game_mode_info:message` (`mp_room.go:1459-1464`) |
| 2469 | MPBeaconPlayerReadyReq | Client → Server | `HandleBeaconReady` (`mp_room.go:1366`) | `team_id:uint32`, `is_ready:bool`; the field actually read is `is_ready` (`mp_room.go:1369`) |
| 2470 | MPBeaconPlayerReadyRsp | Server → Client | None (sent by `HandleBeaconReady`) | `status:enum` |
| 2501 | MPPlayRoomEventReq | Client → Server | `HandleRoomEvent` (`mp_room.go:1517`) | `events:message[]`, each entry containing `event_type` and `player_id` |
| 2502 | MPPlayRoomEventRsp | Server → Client | None (sent by `HandleRoomEvent`) | `status:enum` |
| 2504 | MPPlayRoomEventNotice | Server → Client | None (sent by `HandleRoomEvent`) | `status:enum`, `events:message[]`, excluding the requester (`mp_room.go:1557-1559`) |
| 2505 | MPPlayRoomReadyReq | Client → Server | `HandleRoomReady` (`mp_room.go:1496`) | `ready:bool` |
| 2506 | MPPlayRoomReadyRsp | Server → Client | None (sent by `HandleRoomReady`) | `status:enum` |
| 2514 | MPPlayRoomSettlementNotice | Server → Client | None (sent by `settleRoom`) | `status:enum`, `rank:message`, `rewards:message[]`, `extraRewards:message[]`; the descriptor also has `gameplayId`, `play_mode`, and `total_consume_time`, which the current payload does not fill; count entries are zero-valued (`mp_room.go:414-442`, `mp_room.go:1601-1609`) |
| 2515 | MPPlayRoomRewardInfoReq | Client → Server | `HandleRoomRewardInfo` (`mp_room.go:1614`) | No business fields |
| 2516 | MPPlayRoomRewardInfoRsp | Server → Client | None (sent by `HandleRoomRewardInfo`) | `status:enum`; six fixed remaining-count fields such as `score_day_remain:uint32` (`mp_room.go:1623-1631`) |
| 2517 | MPPlayRoomExitReq | Client → Server | `HandleRoomExit` (`mp_room.go:1639`) | No business fields |
| 2518 | MPPlayRoomExitRsp | Server → Client | None (sent by `HandleRoomExit`) | `status:enum`, `team_id:uint32` |
| 2519 | MPPlayRoomExitNotice | Server → Client | None (sent by `HandleRoomExit`) | `status:enum`, `team_id:uint32`, `player_id:uint32` |
| 2551 | UploadPhotoShareReq | Client → Server | `HandleUpload` (`photo_share.go:566`) | `file:bytes`, `title:string`, `tag1:string`, `tag2:string`, `tag3:string`, `camera_param:message`, `is_activity:bool` |
| 2552 | UploadPhotoShareRsp | Server → Client | None (sent by `HandleUpload`) | `status:enum`; `info:message` is `PhotoDetailInfo` (`photo_share.go:567-573`, `photo_share.go:643`) |
| 2553 | ChangePhotoShareTitleReq | Client → Server | `HandleChangeTitle` (`photo_share.go:649`) | `code:int64`, `title:string`, `tag1:string`, `tag2:string` |
| 2554 | ChangePhotoShareTitleRsp | Server → Client | None (sent by `HandleChangeTitle`) | `status:enum`, `title:string`, `tag1:string`, `tag2:string` |
| 2555 | PhotoShareSearchReq | Client → Server | `HandleSearch` (`photo_share.go:719`) | `search_type:enum`, `text_type:enum`, `text:string`, `startIndex:uint32`, `endIndex:uint32` |
| 2556 | PhotoShareSearchRsp | Server → Client | None (sent by `HandleSearch`) | `status:enum`, `photos:message[]`, `totalNum:uint32`, `endIndex:uint32`, `todayUploadLimit:uint32`, `uploadMaxNum:uint32` |
| 2557 | PhotoShareDetailReq | Client → Server | `HandleDetail` (`photo_share.go:844`) | `code:int64`, `search_type:enum`; the field actually read is `code` (`photo_share.go:851`) |
| 2558 | PhotoShareDetailRsp | Server → Client | None (sent by `HandleDetail`) | `status:enum`; `info:message` is `PhotoDetailInfo` |
| 2559 | OperatePhotoShareReq | Client → Server | `HandleOperate` (`photo_share.go:868`) | `code:int64`, `operate_type:enum`, `activity_id:uint32`; the fields actually read are `code` and `operate_type` (`photo_share.go:878-879`) |
| 2560 | OperatePhotoShareRsp | Server → Client | None (sent by `HandleOperate`) | `status:enum`, `code:int64` |
| 2561 | PhotoShareCopyFashionDyeReq | Client → Server | `HandleCopyFashionDye` (`photo_share.go:932`) | `code:int64`, `outfit:message`, `activity_id:uint32`; the fields actually read are `code` and `outfit.dyeSchemes` (`photo_share.go:939-958`) |
| 2562 | PhotoShareCopyFashionDyeRsp | Server → Client | None (sent by `HandleCopyFashionDye`) | `status:enum` only: `StatusCode_OK` on success, `StatusCode_BAD_REQ` for an out-of-range scheme index, and `StatusCode_PS_NOT_EXIST` for a missing photo (`photo_share.go:935`, `photo_share.go:983`) |
| 2563 | PhotoSharePaymentAddUploadGridReq | Client → Server | `HandleAddUploadGrid` (`photo_share.go:989`) | No business fields |
| 2564 | PhotoSharePaymentAddUploadGridRsp | Server → Client | None (sent by `HandleAddUploadGrid`) | `status:enum` |

Photo requests are strictly decoded through `photoReq` with `DecodeBody(msgID, 0, payload)`; on failure, each handler returns `StatusCode_BAD_REQ` or `StatusCode_PS_NOT_EXIST` (`photo_share.go:334-343`)

## 4. Configuration Table Dependencies

| Table Name | Primary Key | Purpose | Behavior When Missing |
| --- | --- | --- | --- |
| `TeamGameplay.Mode` (`TeamGameplay.bytes`) | `ID`, expanded by `ModeItems` into `ModeID` and `SubModeID` | `FindTeamMode` provides `PlayMode` and `GameplayID`, written into `MPGameModeInfoState` (`gamedata/gamedata.go:1291-1320`, `mp_room.go:790-805`) | When both the mode ID and sub-mode ID are non-zero and no match is found, team creation returns `StatusCode_MP_INVALID_TEAM_TYPE` (`mp_room.go:720-725`); on other paths `mpModeFor` returns zero-value mode information |
| `GlobalConfig` | Key `PhotoWall_Daily_Limit` | `GlobalInt` reads the daily upload limit; when the key is missing or unparseable, it falls back to `DefaultDailyUploadLimit=20` (`photo_share.go:74-78`, `photo_share.go:248-260`, `gamedata/gamedata.go:1184-1194`) | A key value less than or equal to 0 also falls back to 20 (`photo_share.go:256-259`); tests override the key with `gamedata.Empty()` (`photo_share_test.go:351-352`) |
| `TeamModeLimits` callback | `modeID`, `subModeID` | Returns member-count bounds by mode; written into `MinMembers` / `MaxMembers` at team creation and mode change (`mp_room.go:76-78`, `mp_room.go:727-739`, `mp_room.go:857-862`) | When the callback is `nil`, team creation uses 1 and 4; when it returns 0, the bounds fall back to 1 and 4 respectively, and when the lower bound exceeds the upper bound, the lower bound is clamped to the upper bound (`mp_room.go:727-739`) |

The production constructor `NewEngine` only calls `NewMPManager()` and `NewPhotoShareManager()`; no assignment to `TeamModeLimits` appears in the source (`internal/game/engine.go:125-126`); the callback is assigned in `mp_room_test.go:679` to verify that the upper bound takes effect

Other values come from constants rather than configuration tables: the default upload grids `DefaultUploadMaxNum=50` (`photo_share.go:44`), the per-expansion increment `photoGridGrowth=5` (`photo_share.go:49`), the per-photo limit `MaxPhotoBytes=8*1024*1024` (`photo_share.go:34`), settlement reward item 101 in quantity 100 (`mp_room.go:71-74`), and the default match duration `genericRoomDurationSeconds=600` (`internal/game/commerce_generic.go:51`)

## 5. Key Call Chains and State Machines

### 5.1 Team Creation, Invitation, Joining, Readiness, and Game Start

After a client initiates team creation with 2406, the leader invites through 2443 and the invitee joins through 2445; both parties set their readiness through 2469 or `SetMemberReady`, and finally the leader sends 2431 to start the game. In 2431 the server validates the leader, room occupancy, member count, and that all members are ready before creating the room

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

Key steps and basis

| Step | Action | Source Location |
| --- | --- | --- |
| 1 | Trim whitespace from the team name, check for an empty string, more than 32 runes, and an all-digit name; after validating that the mode exists, obtain the member-count bounds from the callback | `mp_room.go:698-739` |
| 2 | Under the write lock, check that the player is not in another team, allocate a team ID with `nextTeamID.Add(1)`, create the team, and write `byPID` | `mp_room.go:741-765` |
| 3 | An invitation requires the requester to be the leader, the team not to be full, and the invitee not to be in another team; returns 2444 and pushes 2454 | `mp_room.go:1123-1151` |
| 4 | Joining writes `Members` and `byPID`, syncs the beacon member roster, returns 2446, and pushes 2458 and 2462 | `mp_room.go:1161-1207` |
| 5 | `SetMemberReady` writes `Ready` when both `Room` and `SettledRoom` are nil; when a beacon exists, it decides whether to push 2430 based on whether `CanStart` flips | `mp_room.go:1318-1361` |
| 6 | Game start validates leader identity, whether `Room` and `SettledRoom` are occupied, the member lower and upper bounds, and that all members are `Ready` | `mp_room.go:1382-1422` |
| 7 | `nextRoomID.Add(1)` allocates a room ID, `Room.Members` is initialized from the actual team members, and the beacon is set to `mpBeaconStarted` | `mp_room.go:1423-1445` |
| 8 | Returns 2432, broadcasts 2465, pushes 2468 to each member, and finally pushes 2304 with the remaining duration | `mp_room.go:1453-1470` |

### 5.2 Beacon Placement and Member Roster Sync

Beacon actions are initiated only by the leader, and the session's scene must be `DefaultHubSceneID`. 2415 returns to the requester, 2418 is sent only to team members, and 2424 is sent only to non-members in the same channel

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine
    participant M as MPManager
    participant S as Session
    C->>E: 2414 MPBeaconActionReq
    E->>M: HandleBeaconAction
    M->>M: mpSyncBeaconMembers and mpTeamCanStart
    M-->>C: 2415 MPBeaconActionRsp
    M-->>C: 2418 MPTeamBeaconNotice
    M-->>S: 2424 SceneMPBeaconNotice
```

Action branches and writes

| `action` | Prerequisite | State and Field Writes | Failure Status |
| --- | --- | --- | --- |
| `mpBeaconActionPlace` | Leader and hub; create a new beacon when `Beacon` is `nil`; when it is non-nil and the state is not `mpBeaconStarted`, refresh position, rotation, scene, channel, name, and mode | `mpBeaconPlaced`, followed by `mpSyncBeaconMembers` and a `CanStart` recomputation (`mp_room.go:973-1008`) | When the state is `mpBeaconStarted`, returns `mpBeaconDuplicated` (`mp_room.go:982-988`) |
| `mpBeaconActionMove` | `Beacon` is non-nil and its state is not `mpBeaconStarted` | Writes `Position` and `Rotation`, sets the state to `mpBeaconMoving`, and syncs the member roster (`mp_room.go:1024-1034`) | No beacon returns `mpBeaconNotExist`; an already-started game returns `mpBeaconCannotMove` (`mp_room.go:1010-1023`) |
| `mpBeaconActionCallIn` | Same as above | State `mpBeaconCallingIn`, syncs the member roster (`mp_room.go:1028-1034`) | Same as above |
| `mpBeaconActionRetive` | `Beacon` is non-nil and the team has one member | Clears `Beacon`; broadcasts an empty beacon via 2418 and a tombstone via 2424 based on the pre-retrieval snapshot (`mp_room.go:1035-1055`, `mp_room.go:1078-1088`) | No beacon returns `mpBeaconNotExist`; multiple members return `mpBeaconCannotRetrieve` (`mp_room.go:1036-1049`) |

Triggers for a member-roster refresh include placement, movement, call-in (`mp_room.go:996`, `mp_room.go:1007`, `mp_room.go:1034`), joining (`mp_room.go:1187`), quitting (`mp_room.go:1232`), kicking (`mp_room.go:1269`), readiness (`mp_room.go:1336`), a regular member disconnecting (`mp_room.go:660`), and the last member leaving the room (`mp_room.go:1678`). `mpSyncBeaconMembers` rebuilds the map from `team.Members`, with each member's `Ready` as the value (`mp_room.go:393-402`)

### 5.3 In-Game Events, Settlement, Queries, and Exit

| Step | Trigger and Condition | Action | Source Location |
| --- | --- | --- | --- |
| 1 | 2501 and the player is in the member roster of `Room` or `SettledRoom` | Under the lock, fill in `player_id` and identify `GameFinish`; outside the lock, return 2502 and broadcast 2504 | `mp_room.go:1517-1559` |
| 2 | `finished` is true and `alreadySettled` is false | Calls `settleRoom`; when already settled, the event is still broadcast and only reward granting is suppressed | `mp_room.go:1560-1564`, `mp_room.go:1527-1532` |
| 3 | `room.Settled` or `team.settledRooms[room.RoomID]` is false | Sets both to true, sets `team.Room` to `nil`, and moves the room into `SettledRoom` | `mp_room.go:1567-1584` |
| 4 | Reward granting succeeds for each member | `rewards` in 2514 is written only after `GrantItem(pid, 101, 100)` succeeds | `mp_room.go:1590-1599` |
| 5 | 2515 query | Matches in `SettledRoom` through `roomOfLocked` and returns the fixed remaining counts | `mp_room.go:1473-1492`, `mp_room.go:1614-1632` |
| 6 | 2517 exit | Removes room members and clears `Ready`; when the last member exits, reclaims the room and `SettledRoom`, resets all members' readiness and the beacon state, returns 2518, and pushes 2519 | `mp_room.go:1639-1692` |
| 7 | Room reclaim | Broadcasts 2467; team disbandment, leader disconnect, and the last member's exit share this broadcast | `mp_room.go:511-516`, `mp_room.go:689`, `mp_room.go:1312`, `mp_room.go:1690` |

### 5.4 Disconnect Handling

`HandlePlayerDisconnect` handles only players already registered in `byPID` (`mp_room.go:636-645`)

| Disconnected Player | Team and Room Handling | Notifications |
| --- | --- | --- |
| Leader | `dissolved` is true; deletes `byPID` for all members and deletes `teams[teamID]` (`mp_room.go:651-656`) | Based on the pre-disbandment snapshot, sends an empty beacon via 2418 and a tombstone via 2424, pushes 2453, and pushes 2467 when a room exists (`mp_room.go:682-690`) |
| Regular member | Deletes the member's own entries in `Members` and `byPID`, syncs the beacon member roster; removes them from `Room` and `SettledRoom`, and reclaims the room when the member count reaches 0 (`mp_room.go:657-675`) | Pushes 2458 to the remaining members, pushes 2453 to the former member, and pushes 2467 when the room is reclaimed (`mp_room.go:680-690`) |

### 5.5 Photo Share Call Chain

| Path | Entry and Response | Key Handling |
| --- | --- | --- |
| Upload | 2551 → `HandleUpload` → 2552 | Decode the request; `file` is non-empty; `len(file) <= MaxPhotoBytes`; WebP magic number; daily quota; after `nextCode.Add(1)`, write to disk, construct a `PhotoRecord`, and write KV (`photo_share.go:566-643`) |
| Search | 2555 → `HandleSearch` → 2556 | Filters and sorts by `search_type`, paginates by `startIndex`/`endIndex`; both the success and failure branches return `todayUploadLimit` and `uploadMaxNum` (`photo_share.go:719-838`) |
| Detail | 2557 → `HandleDetail` → 2558 | When `Status == photoAuditError` and the viewer is not the author, returns `StatusCode_PS_NOT_EXIST`; `detailMap` computes `likes_status` and `favorite_status` for the viewer (`photo_share.go:844-863`, `photo_share.go:491-529`) |
| Like and unlike | 2559 `photoOperateLike` / `photoOperateLikeCancel` → 2560 | A repeated like returns `StatusCode_PS_LIKE_FAIL`; on unlike, the count decreases by one only when `LikesTotal > 0` (`photo_share.go:888-898`) |
| Favorite and unfavorite | 2559 `photoOperateFavorite` / `photoOperateFavoriteCancel` → 2560 | When the photo is not yet favorited, adds an entry and increments by one; on unfavorite, the count decreases by one only when `FavoriteTotal > 0` (`photo_share.go:899-907`) |
| Delete | 2559 `photoOperateDelete` → 2560 | Only the author may delete; clears the entries in `photos`, `likes`, and each player's `favorites`, then saves after `os.Remove` of the on-disk file (`photo_share.go:908-921`) |
| Copy dye scheme | 2561 → `HandleCopyFashionDye` → 2562 | Validates the `outfit.dyeSchemes` scheme index first, then increments `DyeDownloadTotal` for the target photo and writes the colors into `Schemes`, clearing the pending colors of the same scheme (`photo_share.go:932-984`) |
| Expansion | 2563 → `HandleAddUploadGrid` → 2564 | `extraGrids[pid] += photoGridGrowth`; after saving, returns `StatusCode_OK` (`photo_share.go:989-996`) |

Search sort order: `HandleSearch` first sorts all records by `UploadTime` descending, and by `Code` descending when `UploadTime` values are equal (`photo_share.go:748-753`); `photoSearchTotal` and `photoSearchActivityRank` then re-sort by `LikesTotal` descending (`photo_share.go:767-771`, `photo_share.go:795-799`)

## 6. Concurrency, Lock Ordering, and Invariants

### 6.1 Lock Objects

| Lock | Protected Objects | Basis |
| --- | --- | --- |
| `MPManager.mu` | `teams`, `byPID`, and the mutable fields of `MPTeam`, `MPBeaconState`, and `MPRoomState` inside handler critical sections | Write-lock entry points at `mp_room.go:741`, `mp_room.go:952`, `mp_room.go:1319`, `mp_room.go:1382`, `mp_room.go:1567`, `mp_room.go:1641`; read-lock entry points at `mp_room.go:621`, `mp_room.go:877`, `mp_room.go:1104`, `mp_room.go:1616`, `mp_room.go:1771` |
| `PhotoShareManager.mu` | `photos`, `dailyUploads`, `extraGrids`, `likes`, `favorites` | Write locks at `photo_share.go:596`, `photo_share.go:657`, `photo_share.go:880`, `photo_share.go:963`, `photo_share.go:991`, `photo_share.go:1002`; read locks at `photo_share.go:271`, `photo_share.go:290`, `photo_share.go:742`, `photo_share.go:852` |
| `Engine.sessionsMu` | `onlineByPID` session index | `BindMPSession` write lock at `mp_room.go:470-472` |

`nextCode` is an `atomic.Int64` (`photo_share.go:133`), and `nextTeamID` / `nextRoomID` are `atomic.Uint32` (`mp_room.go:154-155`); their increments do not go through the two locks above

### 6.2 Lock Ordering and Critical Sections

| Order | Operation | Location |
| --- | --- | --- |
| 1 | `mp.mu.Lock()` → read the team snapshot and member IDs → unlock → then send the network frame | `mp_room.go:1382-1470`, `mp_room.go:1520-1559`, `mp_room.go:1641-1682` |
| 2 | `mp.mu.Lock()` → set the settlement flag and ledger → unlock → `GrantItem` one by one → send 2514 | `mp_room.go:1567-1609` |
| 3 | `mp.mu.Lock()` → delete the team and indexes → unlock → broadcast the removal based on the pre-disbandment snapshot | `mp_room.go:1284-1313`, `mp_room.go:640-690` |
| 4 | `m.mu.Lock()` → validate the quota → write to disk and write metadata and quota → `save()` → unlock | `photo_share.go:596-643` |
| 5 | `m.mu.RLock()` → construct `all` and the page → unlocking is done by `defer` → return 2556 | `photo_share.go:742-838` |

`HandleRoomEvent` and `settleRoom` both move network writes to after unlocking; the comments record that the purpose is to keep slow clients from blocking the room (`mp_room.go:1534-1536`, `mp_room.go:1587-1589`)

`uploadMaxNum` takes its own read lock internally, so call sites cannot hold `m.mu`; the locked path uses `uploadMaxNumLocked` instead (`photo_share.go:284-300`, `photo_share.go:837`). `load` and `save` likewise require the caller to hold the write lock or to be in the initialization phase (`photo_share.go:162-165`, `photo_share.go:221-224`)

### 6.3 Deduplication and Idempotence

| Mechanism | Implementation | Basis |
| --- | --- | --- |
| Notification deduplication by session | `sendMPNotices` uses `seen[sess.ID()]` to skip repeated delivery to the same session | `mp_room.go:475-488` |
| Settlement ledger | The double check of `team.settledRooms[room.RoomID]` and `room.Settled` means a given room ID enters the reward-granting flow once | `mp_room.go:143-145`, `mp_room.go:1569-1579` |
| Duplicate game-start interception | Returns `StatusCode_FAIL` when `team.Room != nil || team.SettledRoom != nil` | `mp_room.go:1395-1404` |
| Like and favorite deduplication | `likes[code][pid]` and `favorites[pid][code]` are boolean sets, so repeated operations do not accumulate counts | `photo_share.go:450-486`, `photo_share.go:888-907` |
| Team index consistency | `byPID` and `teams` are added and removed together in the team-creation, joining, quitting, kicking, disbandment, and disconnect paths | `mp_room.go:761-762`, `mp_room.go:1185-1186`, `mp_room.go:1230-1231`, `mp_room.go:1267-1268`, `mp_room.go:1300-1303`, `mp_room.go:653-659` |

### 6.4 Invariants

| Invariant | Condition for Holding |
| --- | --- |
| A player joins at most one MP team | `byPID` is checked before team creation and joining (`mp_room.go:742-748`, `mp_room.go:1162-1168`) |
| 2418 and 2424 have disjoint audiences | 2418 targets `teamMemberPIDs`; 2424 skips team members and the requester (`mp_room.go:523-547`, `mp_room.go:1093-1098`) |
| A settled room grants rewards once | `GrantItem` is called only after both the ledger entry and the room flag are set (`mp_room.go:1574-1599`) |
| A team can start a new game after room reclaim | When the last member exits, `Room` and `SettledRoom` are both set to `nil` and all members' `Ready` flags are reset (`mp_room.go:1662-1680`) |
| Photo codes increase and skip used codes | `nextCode.Add(1)`; on load, the larger of the snapshot value and the maximum photo code plus one is taken (`photo_share.go:607`, `photo_share.go:192-218`) |
| Disk files and records are added and removed together | A successful upload writes the file and then the record; a deletion is followed by `os.Remove` (`photo_share.go:613-639`, `photo_share.go:913-919`) |

## 7. Related Tests and Acceptance Commands

Test files: `internal/game/mp_room_test.go` (`package game_test`, sessions built with `net.Pipe` and handlers called directly, see `mp_room_test.go:51-76`), `internal/game/photo_share_test.go` (`package game`, temporary SQLite and `t.TempDir()`, see `photo_share_test.go:38-65`), `internal/game/r3_mp_test.go` (reuses MP test helpers, see `r3_mp_test.go:1-6`), and `internal/game/r3_generic_test.go`

| Test Function | Verified Content | Command |
| --- | --- | --- |
| `TestMPTeamCreateAndValidation` | 2406 with an empty team name returns `StatusCode_MP_TEAM_NAME_EMPTY`; a valid team creation returns `team_detail.base` with a current member count of 1 and an upper limit of 4 (`mp_room_test.go:259-293`) | `go test ./internal/game -run TestMPTeamCreateAndValidation -count=1` |
| `TestMPInviteJoinReadyAndStart` | Invite 2443, join 2445, starting while not ready returns `StatusCode_MP_TEAM_NOT_READY`, and starting after all members are ready delivers 2465 and 2468 (`mp_room_test.go:295-364`) | `go test ./internal/game -run TestMPInviteJoinReadyAndStart -count=1` |
| `TestMPBeaconActionsAndChannelQuery` | State changes for 2414 placement, movement, and retrieval, and 2424 filtering by channel (`mp_room_test.go:366-415`) | `go test ./internal/game -run TestMPBeaconActionsAndChannelQuery -count=1` |
| `TestMPRoomEventSettlementAndExit` | 2501 event fills in `player_id`, 2514 settlement, 2515 query, 2517 exit, and 2519 notice (`mp_room_test.go:417-490`) | `go test ./internal/game -run TestMPRoomEventSettlementAndExit -count=1` |
| `TestMPNotInTeamAndQuitDismiss` | Quitting without a team returns `StatusCode_MP_NOT_IN_TEAM`, the leader cannot quit, and 2453 follows disbandment (`mp_room_test.go:492-531`) | `go test ./internal/game -run TestMPNotInTeamAndQuitDismiss -count=1` |
| `TestMPConcurrentReady` | Four concurrent `SetMemberReady` calls (`mp_room_test.go:533-546`) | `go test ./internal/game -run TestMPConcurrentReady -count=1` |
| `TestMPRoomSettlementGrantsItems` | 2514 actually grants item 101×100, and a repeated GameFinish does not grant rewards again (`mp_room_test.go:569-643`) | `go test ./internal/game -run TestMPRoomSettlementGrantsItems -count=1` |
| `TestMPRoomExitReclaimsEmptyRoom` | After the last member exits the room, another exit returns `StatusCode_MP_PLAYER_NOT_IN_ROOM` (`mp_room_test.go:648-670`) | `go test ./internal/game -run TestMPRoomExitReclaimsEmptyRoom -count=1` |
| `TestMPTeamModeLimitsApplied` | The `TeamModeLimits` callback changes the upper limit to 2, and the third member's join returns `StatusCode_MP_TEAM_FULL` (`mp_room_test.go:675-709`) | `go test ./internal/game -run TestMPTeamModeLimitsApplied -count=1` |
| `TestMPBeaconPlaceFillsMembersAndRefreshes` | Placement writes the full member roster, and a repeated PLACE refreshes position and `can_start` (`mp_room_test.go:721-791`) | `go test ./internal/game -run TestMPBeaconPlaceFillsMembersAndRefreshes -count=1` |
| `TestMPBeaconNoticesUseDisjointAudiences` | Each team member receives one 2418 and zero 2424 notices; channel non-members receive the reverse (`mp_room_test.go:796-837`) | `go test ./internal/game -run TestMPBeaconNoticesUseDisjointAudiences -count=1` |
| `TestMPBeaconMemberListFollowsRoster` | The beacon member roster refreshes on joining, readiness, and quitting (`mp_room_test.go:842-906`) | `go test ./internal/game -run TestMPBeaconMemberListFollowsRoster -count=1` |
| `TestMPTeamDismissRemovesSceneBeacon` | After team disbandment, 2418 clears the beacon and 2424 sends a tombstone, leaving the channel query empty (`mp_room_test.go:911-960`) | `go test ./internal/game -run TestMPTeamDismissRemovesSceneBeacon -count=1` |
| `TestMPLeaderDisconnectRemovesSceneBeacon` | After a leader disconnect disbands the team, the beacon is removed in the same way (`mp_room_test.go:965-1010`) | `go test ./internal/game -run TestMPLeaderDisconnectRemovesSceneBeacon -count=1` |
| `TestR3MPNotInTeamNotice` | 2456 fills in `msg_id=2447` and `packet_id=1` (`r3_mp_test.go:15-32`) | `go test ./internal/game -run TestR3MPNotInTeamNotice -count=1` |
| `TestR3MPBeaconNoticeKeysUseOwner` | The 2424 dictionary key is `owner_id`, and 2430's `team_id` equals `owner_id` (`r3_mp_test.go:34-90`) | `go test ./internal/game -run TestR3MPBeaconNoticeKeysUseOwner -count=1` |
| `TestR3MPRoomDismissOnTeamDismiss` | On disbandment, former team members receive 2453 and 2467 (`r3_mp_test.go:92-140`) | `go test ./internal/game -run TestR3MPRoomDismissOnTeamDismiss -count=1` |
| `TestR3MPRoomDismissOnLastExit` | After the last member exits the room, the other members receive 2467 (`r3_mp_test.go:142-186`) | `go test ./internal/game -run TestR3MPRoomDismissOnLastExit -count=1` |
| `TestPhotoShareUploadAndValidation` | Non-WebP and short payloads return `StatusCode_BAD_REQ`; a valid upload is written to disk and its metadata is restored from KV (`photo_share_test.go:134-189`) | `go test ./internal/game -run TestPhotoShareUploadAndValidation -count=1` |
| `TestPhotoShareChangeTitlePermission` | The author may change the title and tags; changes by non-authors do not take effect (`photo_share_test.go:191-226`) | `go test ./internal/game -run TestPhotoShareChangeTitlePermission -count=1` |
| `TestPhotoShareSearchPaging` | 2556 page item count, `totalNum`, and preview entry states (`photo_share_test.go:228-275`) | `go test ./internal/game -run TestPhotoShareSearchPaging -count=1` |
| `TestPhotoShareOperateAndDye` | Likes, favorites, detail state, two dye copies adding two, deletion of the on-disk file, and expansion by five grids (`photo_share_test.go:277-346`) | `go test ./internal/game -run TestPhotoShareOperateAndDye -count=1` |
| `TestPhotoShareDailyLimitAndReset` | The daily quota decreases with uploads and is reset by `ResetPhotoQuota` and `ResetDailyQuota(0)` (`photo_share_test.go:348-407`) | `go test ./internal/game -run TestPhotoShareDailyLimitAndReset -count=1` |
| `TestPhotoShareWebPRawStorage` | The bytes written to disk match the original upload; `weaponId` and `badge` take default values (`photo_share_test.go:409-442`) | `go test ./internal/game -run TestPhotoShareWebPRawStorage -count=1` |
| `TestPhotoSearchTodayUploadLimitConsistency` | The 2556 success and failure branches return the same `todayUploadLimit` (`photo_share_test.go:447-482`) | `go test ./internal/game -run TestPhotoSearchTodayUploadLimitConsistency -count=1` |
| `TestPhotoShareUploadUsesPlayerHead` | Upload uses the player's avatar, falling back to 9005 when the avatar is 0 (`photo_share_test.go:487-529`) | `go test ./internal/game -run TestPhotoShareUploadUsesPlayerHead -count=1` |
| `TestPhotoShareCopyFashionDyePersistsScheme` | The dye scheme carried by 2561 lands in the archive, and an out-of-range scheme index returns `StatusCode_BAD_REQ` without counting | `go test ./internal/game -run TestPhotoShareCopyFashionDyePersistsScheme -count=1` |
| `TestR3Generic2304DurationIntValue` | 2304 `Params[0].int_value` and `gid=1` are readable under the strict descriptor (`r3_generic_test.go:132-151`) | `go test ./internal/game -run TestR3Generic2304DurationIntValue -count=1` |
| `TestR3Generic2306ReadyBoolValue` | 2306 `Params[0].bool_value` and `gid=3` are readable under the strict descriptor (`r3_generic_test.go:156-185`) | `go test ./internal/game -run TestR3Generic2306ReadyBoolValue -count=1` |
| `TestR3Generic2304DurationPushFrame` | `PushGenericDurationNotice` actually emits a 2304 frame that can be strictly decoded (`r3_generic_test.go:278-337`) | `go test ./internal/game -run TestR3Generic2304DurationPushFrame -count=1` |
| `TestR3Generic2304DurationRemainSeconds` | The remaining-seconds value at four boundaries: partially elapsed, timed out, future start, and empty room (`r3_generic_test.go:342-361`) | `go test ./internal/game -run TestR3Generic2304DurationRemainSeconds -count=1` |

Additional acceptance commands

| Command | Purpose |
| --- | --- |
| `go test ./internal/game -run 'TestMP' -count=1` | Runs all top-level tests in the MP domain |
| `go test ./internal/game -run 'TestR3MP' -count=1` | Runs MP notification regression tests |
| `go test ./internal/game -run 'TestPhoto' -count=1` | Runs all photo share tests |
| `go test ./internal/game -run 'TestMP\|TestPhoto\|TestR3MP\|TestR3Generic2304\|TestR3Generic2306' -race -count=1` | Runs the relevant tests under race detection |

The tests use system-assigned pipes and temporary directories (`mp_room_test.go:202-205`, `photo_share_test.go:38-56`); no fixed port or external service is needed
