# Game Core Engine

`Engine` (`Engine` and `OnPacket` in `internal/game/engine.go`) is the entry point for login, the lobby, and same-screen scene sync
In the current implementation, its scope covers session ownership, request dispatch, and the sync beat

Inventory, quest, garden, and most other business state machines live in domain handlers, so this page mainly covers their seams with the core (see [Game Subsystems](game-systems_en-US.md))
Static tables are decoded from the external container into a read-only index; `Engine` queries the index without writing back (see [Architecture Overview](overview_en-US.md))

## Request Dispatch and Fallback

`OnPacket` handles the rejected-session registry, the auth gate, key-log filtering, and sequence dedup before dispatching by message ID to a domain handler

A trimmed skeleton keeps the `OnPacket` order and leaves out the key-log branch:

```go
func (e *Engine) OnPacket(sess *netx.Session, pkt netx.Packet) {
	msgID, packetID := pkt.Head.MsgID, pkt.Head.PacketID
	pid, _ := sess.PlayerInfo()
	if e.isSessionRejected(sess) { return } // rejection registry runs before dedup and routing
	if pid == 0 && msgID != 1001 && msgID != 2201 { return } // auth gate: adjacent reply or silent drop
	if pid != 0 && pkt.Head.SeqID > 0 && e.seqDedup != nil && msgID != 1001 && msgID != 1003 && msgID != 1005 && msgID != 1007 &&
		e.seqDedup.CheckAndMark(pid, pkt.Head.SeqID) { return } // duplicate sequences are dropped
	switch msgID {
	case 1001: e.handleVerifyLoginToken(sess, pkt)
	case 1203: e.handlePlayerSceneRecord(sess, pkt)
	default:
		if rspID, body, ok := e.reg.EncodeStatusOKRspOnly(msgID); ok { _ = sess.SendRaw(rspID, packetID, body) }
	}
}
```

- The rejected registry runs before dedup and routing. Packets replayed by an old session inside the takeover flush window are dropped, with no business side effects
- Unauthenticated sessions get the adjacent response with an unauthenticated status for everything except token verify and log auth. When no safe adjacent response exists, the packet is silently dropped instead
- Sequence dedup judges by a per-player window and drops repeats without executing business. The three login steps and ping skip dedup, so a re-login sequence reset is not blocked by a stale window
- Key logging is decided by allowlist before deserialization. Unlisted high-frequency packets skip decode and formatting; debug mode records everything

Unimplemented requests fall back through the protocol registry
When a request name ends with the request suffix and an adjacent response carries a status enum, the fallback replies with a minimal success response

| Case | Handling |
| --- | --- |
| Adjacent response with a status enum exists | Reply with the adjacent response and a success status so the client UI does not stall |
| A notice exists with no adjacent response | No fallback and no synthesized downstream frame |
| Unassigned ID or no adjacent response | No fallback and the request ends without a response |

This fallback lets unbuilt gameplay pass login and the lobby first
The cost is a successful UI over unchanged state, so debugging should first confirm the request actually reached a domain handler

`Engine` construction holds the scene, world-interact, multiplayer, gomoku, and photo sub-managers plus the player lock table and deduper
Domain handlers call back into them through the dispatch table (`NewEngine` in `internal/game/engine.go`)

## Three-Step Login Handshake

| Step | Uplink | Server action | Downstream focus |
| --- | --- | --- | --- |
| Step one | Token verify request | Resolve the account through the token store, bind it to the session, run takeover first when needed | Reply with account type, device ID, and whether the server is open |
| Step two | Player login request | Load or create the player profile, judge whether reconnect holds, issue the client log token | Reply with server time, register time, and the log token |
| Step three | Main data request | Run login load self-heal before assembling profile, roster, team, and unlock snapshots | Reply with main data and continue into the lobby burst |

An invalid token in step one replies with an invalid-token status and closes the connection
A session already bound to another account gets a generic failure; a repeat request bound to the same account replies success without re-running takeover (`handleVerifyLoginToken` in `internal/game/engine.go`)

Reconnect in step two holds when this process dedup window still has a sequence record for the player with a nonzero sequence
When it holds, sequences are echoed and the server sequence advances; otherwise the window is cleared and the client falls back to a full load (`handlePlayerLogin` in `internal/game/engine.go` and `SeqDeduper` in `internal/game/lock_seq.go`)

```mermaid
flowchart TD
    verify[Token verify request] --> bind{Resolve account and bind session}
    bind -->|Invalid token| close_conn[Reply invalid token and close]
    bind -->|Bound| login[Player login request]
    login --> profile[Load or create profile]
    profile --> reconnect{Sequence left in this process}
    reconnect -->|Yes| bump_seq[Echo sequences and advance server sequence]
    reconnect -->|No| clear_seq[Clear dedup window for full load]
    bump_seq --> main_data[Main data request]
    clear_seq --> main_data
    main_data --> heal[Login load self-heal]
    heal --> lobby[Assemble main data into lobby burst]
```

Step three calls `repairPlayerDataOnLogin` (`internal/game/player_selfheal.go`) before assembly
Persistence happens when something actually changed

- An abnormal channel in a non-garden scene falls back to the default channel. Garden-like scenes skip this repair because their channel is the host player ID
- When the active equipment preset references a missing or mis-owned weapon instance, repointing prefers an already worn instance of this character. Without one, an unreferenced idle instance is attached, and no equipment is created
- Riddle and flag IDs that no longer exist in config, plus zero-value gather weapons, are removed from world extension state. Cross-scene progress that is still valid under config is kept as is
- Legacy challenge stars are recomputed from best millisecond times against config thresholds, keeping the higher of the old and recomputed values. The version marker stops repeat migration once it lands

## Lobby Init Burst and Heartbeat

After the main data reply the server pushes init snapshots in sequence
The frame count varies with save data and activity switches, so the client waits for required IDs instead of counting a fixed number of frames (`handlePlayerMainData` in `internal/game/engine.go`)

1. Achievement backfill and player level-exp frames level out stored progress before aligning the level display
2. The time-offset frame sends server milliseconds and offset to the client clock
3. The six activity init frames go out in order when static tables are available; when tables are missing, the whole group is skipped
4. Pack frames push statically renderable items in per-frame chunks and append persisted equipment instances; an empty inventory still sends one empty frame for timing
5. Shop init and daily task frames then fill the shelves and daily panels; missing shop tables omit the shelf field while still replying success
6. The appearance batch covers expressions, actions, flags, the bless tree, and cosmetic item chunks; each batch is sent when its IDs are non-empty
7. The chat channel frame carries the channel ID stored on the profile
8. Scene entry sends the full scene frame, kept-pose replays, a snapshot of players already in channel, and recent chat history, then broadcasts entry to others

Heartbeat replies with a server timestamp for client latency measurement and touches no business state (`handlePlayerPing` in `internal/game/engine.go`)

The latency field on movement uplinks is clamped at both enqueue and snapshot time
An over-limit value is forwarded at the cap, so abnormal frames do not pollute the same-screen view (`handlePlayerSceneRecord` in `internal/game/engine.go`)

The client log token is issued in step two and kept in process memory
Log auth checks it by player ID lookup, with mismatches and unauthenticated sessions replying invalid-token (`handleClientLogAuth` in `internal/game/engine.go`)

## Takeover, Active Offline, and Disconnect Cleanup

All three leave paths share one cleanup set, differing in trigger order and whether a leave notice is broadcast

| Path | Key order | Leave broadcast |
| --- | --- | --- |
| Takeover | Register the new session owner first, send the offline reason to the old session, dissolve multi actions, release interactables, leave the channel, notify the multiplayer subsystem, then flush and close the old connection | Leave notice to the old channel |
| Active offline | Reply offline first, then register rejection and close, then dissolve actions, release interactables, leave the channel, and notify the multiplayer subsystem | Leave notice to the old channel |
| Natural disconnect | Position and interactable cleanup depends on whether the session was already rejected, and the online record is removed when ownership checks pass | Broadcast when not rejected; rejected paths log instead |

- Rejection registration takes effect before routing. Replays of offline, team, and claim requests from the old session are all dropped
- Online-map removal carries an ownership check and deletes when the current online session is the one being cleaned; dedup clearing carries the same guard, so stale packets cannot clear the new session window
- Multi-action groups dissolve with participant notification during cleanup, so channel partners keep no dangling pose
- Interactable release cleans seats and campfires by old channel and player. Broadcasts use the seats actually released (see `WorldInteractManager` and `ReleasePlayer` in `internal/game/world_interact.go`)

## Scene Channels and the Same-Screen Beat

Channel state lives in `SceneManager` (`internal/game/scene.go`)
The five in-memory tables are keyed by scene-plus-channel or session ID and cleared on process restart

| Table | Contents | Write entry |
| --- | --- | --- |
| Channel member table | Session index per channel | Join and leave |
| Live state table | Position, rotation, character, and the latest raw movement frame | Movement uplink and musical state updates |
| Pending broadcast table | Per-player queued movement frames up to a small cap | Movement enqueue |
| Multi-action group table | Participant set per shared action | Group create and dissolve |
| Kept pose table | Interaction poses replayed to late joiners | Pose write and leave cleanup |

A channel switch sends a leave notice to the old channel before joining the new one
After joining, it writes the requested spawn, then replays the full scene frame and existing player snapshots
Finally it broadcasts entry to the new channel (`handleChangeSceneChannel` and `enterSceneAndBroadcastAt` in `internal/game/engine.go`)

Movement sync is batched by the beat rather than forwarded per packet (`runSceneSyncLoop` in `internal/game/engine.go`)

- The movement spine is `1203` uplinks merging into the pending batch and leaving as batched `1206` downstream every tick. `1201` channel switches skip the batch and take the scene-entry replay path instead
- Movement uplinks get no reply, and processing order is suppression-window check, live-cache write, then cloned enqueue, with at most four frames kept per player in the current channel
- Each global tick drains the whole pending batch at the configured rate, defaulting to five ticks per second with an upper clamp. When the background loop stops, broadcast and periodic time sync stop with it
- With culling on, each channel builds one horizontal grid per tick. Each recipient selects neighbors by ascending distance capped at a top-N count excluding self, and an empty in-radius set sends no empty frame
- With culling off, no grid is built and the full batch is encoded as before, so older clients and configs keep the legacy behavior

```mermaid
sequenceDiagram
    participant C as Client
    participant E as Engine dispatch
    participant S as Scene tables
    participant T as Sync beat
    C->>E: Movement record uplink
    E->>E: Clamp latency field and check suppression window
    E->>S: Write live cache and enqueue pending frame
    T->>S: Drain the whole pending batch
    T->>T: Cull by distance excluding self
    T-->>C: Batched sync downstream frame
```

Scene action notices cover enter, leave, equipment change, and time-of-day update
The time-of-day frame is typed as `TOD_UPDATE`, and the actor is not a recipient of their own action frame (`BroadcastSceneAction` in `internal/game/scene.go`)

Disconnect cleanup separates the member snapshot from sending, as `Leave` copies the remaining members under the scene lock and the caller broadcasts outside it:

```go
// remaining members are copied under the scene lock and the lock is released on return (trimmed from disconnect cleanup)
peers := e.scenes.Leave(sess)
e.scenes.BroadcastSceneAction(peers, pid, []map[string]any{
	{"action_type": "SceneActionType_LEAVE"}, // BroadcastSceneAction skips the actor by actorPID
})
e.mp.HandlePlayerDisconnect(e, pid) // notify the multiplayer subsystem outside the lock to clear team indexes
```

Time-of-day sync runs on a low-frequency tick branch
It targets channels with at least two members and uses another channel member as the witness ID, with time taken as seconds into the day in a fixed timezone (`broadcastSceneTimeSync` in `internal/game/engine.go`)

A separate time-offset notice sends millisecond server time and offset on login and low-frequency ticks
It is a different channel from time-of-day sync (`broadcastTimeSync` in `internal/game/engine.go`)

Archive KV reads are unrelated to movement sync
Empty values for tutorial-class keys fall back to default strings (`handleGetArchiveInfo` in `internal/game/engine.go`)

## Concurrency and Persistence Boundaries

| Lock | Protects | Constraint |
| --- | --- | --- |
| Online map lock | Player-to-session map | Read-modify under ownership check so online judgement and removal share one source |
| Reject registry lock | Taken-over and offlined session set | Judged before dedup and routing |
| Player shard locks | A single player cross-file critical section | Pair locking takes shards in ascending shard order |
| Inventory shared lock | Inventory, garden, world, and dye snapshots | Callers already holding a player lock take the player lock before this lock when charging |
| Scene table lock | The five channel memory tables | Released right after draining, with encoding and sending outside the lock |
| Deduper lock | Per-player sequence window and reconnect flag | Not held together with the online map lock |

- The online map, reject registry, chat history, log tokens, dedup window, and scene tables live in process memory and restart empty
- The player profile and channel number are written back by the switch entry. Business sub-state goes into the KV table by namespace, and the scene tables themselves do not persist
- Scene entry joins the member table first and writes the live cache after. Otherwise the cache entry is discarded because the session is not yet in the target channel bucket

## Tradeoffs and Further Reading

- The fallback success reply prioritizes a usable lobby, so unbuilt domain requests should be spotted in logs and tests rather than inferred from UI state
- The lobby burst promises no fixed frame count, so new init frames should widen the client completion check and add coverage together
- Same-screen culling is approximate throttling rather than a client hard-cull rule, with radius and peer caps under gateway config and full sync as the off state
- Restart-empty in-memory sub-state is an explicit tradeoff, so seats, campfires, and same-screen caches do not recover, and persisted sub-state is treated as the source of progress
- Domain state machines and ledger shapes live in [Game Subsystems](game-systems_en-US.md), and lock ordering rules live in [Concurrency and Invariants](concurrency-and-invariants_en-US.md)
