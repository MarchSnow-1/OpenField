# Concurrency and Invariants

This document collects the hard constraints whose violation deadlocks the server, double-grants rewards, or loses saves. The protocol index lists the full handler list, and [Architecture Overview](overview_en-US.md) covers process lifecycle
Symbol references use file path plus symbol name so implementations stay locatable without line numbers

## Global Lock Order (Deadlock Prevention)

| Order | Rule | Scope |
| --- | --- | --- |
| Inside player shards | `PlayerLockTable.LockPair` acquires shards in ascending index order, locks once when both players share a shard, and `UnlockPair` releases in reverse | Two-player operations, not locked in argument order |
| Player lock before inventory | `lockPlayer` precedes `invMu` and releases in the opposite order | Shop, gacha, progression exchange, and garden placement paths that touch inventory |
| Garden pair before inventory | `lockGardenPlayers` precedes `invMu`, with broadcasting only after unlock | Garden placement, reclaim, held-item switch, and leave cleanup |
| Charge outside subsystem locks | Gomoku charges stakes outside the board lock, then re-acquires it to re-check and refunds on mismatch | Avoids holding the board lock while calling a charge helper that takes `invMu` |
| Self-locking helpers | Grant and consume helpers that take `invMu` themselves run while `invMu` is free, with locked variants inside critical sections | Shared precondition for achievement progress and default-equipment backfill |

- Sharding rule: `PlayerLockTable` indexes sixty-four locks by the low six bits of `pid`. One player shares one lock while distinct players proceed by shard. The zero value is ready to use with nothing persisted
- Two-phase charging: a few quote-then-charge flows release `invMu`, charge through the self-locking variant, then re-lock and re-check whether state changed in the gap, refunding when it did
- No network sends under lock: region state, notices, and leave cleanup broadcast after unlock, since sending under lock drags slow-peer blocking into the critical section
- Exceptions need per-handler confirmation: a few read-only queries and equipment-dye paths take only `invMu` without the player lock. New write paths add the player lock first, with exceptions discussed separately

The minimal single-player write path takes the player shard lock first, then the inventory lock, and sends only after both unlock:

```go
e.lockPlayer(pid)
e.invMu.Lock()
st := e.loadWorldExt(pid)
st.VoiceRegions[vid] = true
e.saveWorldExt(pid, st)
e.invMu.Unlock()
e.unlockPlayer(pid)
_ = sess.SendJSON(1952, pkt.Head.PacketID, out)
```

Cross-player paths do not lock in argument order; they go through ascending-shard paired locking, with `UnlockPair` releasing in reverse order:

```go
e.playerLocks.LockPair(pid, ownerPID)
e.invMu.Lock()
ownerState := e.loadGarden(ownerPID)
e.saveGarden(ownerPID, ownerState)
e.invMu.Unlock()
e.playerLocks.UnlockPair(pid, ownerPID)
```

## Scene Grouping and Async Log Model

- Scene grouping: `SceneManager` keys channel membership and live position snapshots by scene ID plus channel ID under one read-write lock. Broadcasts take a member snapshot before sending outside the lock
- Sync draining: movement frames enter the pending-sync queue, and `runSceneSyncLoop` drains them on the ticker. Same-screen culling computes a visible set per recipient
- Tick clamping: scene sync defaults to five ticks per second, clamping any higher setting to sixty. Culling is enabled by default with configured radius and per-packet peer caps
- Hysteresis: peers enter at the culling radius and leave beyond an extra margin, so boundary oscillation does not flap visibility notifications
- Session cleanup: re-entering a channel first clears the player's stale entries and caches in every channel by player ID, preventing replayed logins from stranding one player in several channels
- Connection egress: each TCP session runs one reader goroutine plus one buffered writer goroutine. Outbound enqueueing stays non-blocking with a full queue closing the connection. The writer flushes in batches
- Log queue: `asynclog.Writer` backs logging with a fixed-capacity queue, truncates each entry to one kilobyte before enqueueing, and counts slow underlying writes separately
- Full-queue policy: a full log queue blocks the caller instead of dropping entries. Shutdown drains within an internal time bound. Stats lines bypass the queue to the console to avoid self-blocking

## Idempotency Deduper

- Window mechanics: `SeqDeduper` keeps the latest one hundred client sequence numbers per player, matching the client resend-cache limit. Once full, it evicts the oldest entry ring-style
- Skip conditions: a zero player ID or sequence number skips dedup entirely. The four login-handshake and heartbeat message classes are exempt, so a relogin resetting client seq is not blocked by a stale window
- Placement: `Engine.OnPacket` calls `CheckAndMark` before business routing to register and test each packet. Hits are dropped wholesale, and side effects happen after the check
- Takeover clearing: a new session clears the window only when ownership already points at it or no session is online. Otherwise the client must redo the full login handshake
- Server sequence: outbound server seq advances monotonically via `BumpServerSeq`. The dedup window stores only client seq, and a restart empties the window together with its session records
- Business ledgers: reward claims and one-time pickups keep separate business-key ledgers. Daily claims use dated keys, one-time keys check and write inside one inventory critical section, and repeats return a repeat status without granting

The pre-routing dedup gate takes this shape, dropping the whole packet before any business handler runs:

```go
if msgID != 1001 && msgID != 1003 && msgID != 1005 && msgID != 1007 {
	if pid != 0 && pkt.Head.SeqID > 0 && e.seqDedup != nil {
		if e.seqDedup.CheckAndMark(pid, pkt.Head.SeqID) {
			return // duplicate: drop before routing
		}
	}
}
```

## Persistence Boundary

| Class | Contents | Rule |
| --- | --- | --- |
| Durable archives | Progression, inventory, shop counts, gacha state and history, world and extension state, abyss and boss-rush state, garden and life state, mail, energy purchase state | The crash-recoverable player assets, written through `player_kv` namespace keys |
| Memory only | Online sessions and rejection table, dedup windows, scene channels and live positions, world interactables, multiplayer teams and rooms, board state | Cleared naturally on restart with no recovery path by design |
| External files | Photo metadata in the key-value archive, photo binaries in the photo directory | Metadata and binaries stay separate and clean up together |

- Single entrypoint: client key-value archives and every business state flow through `GetArchiveKV` and `SetArchiveKV` or the profile save interface, and business code does not assemble SQL
- Save-before-grant is per flow, not global: some flows persist the mail ledger before granting, some write counts before granting, and some ledger after granting, so new grant paths must state their order and rollback point
- Degraded reads: with storage unavailable or a zero player ID, some reads serve an in-memory fallback copy, some return empty state, and world-state writes return silently, so callers must expect emptiness rather than errors
- Failed charges stop everything: a failed charge grants nothing, advances neither purchase counts nor pity counters, and session close runs once through a once-only guard

## Memorial Server Conventions

Memorial branching triggers when config is nil or `server.memorial_mode` is true, so test wiring without config runs as a memorial server by default

| Module | Memorial behavior | Persisted |
| --- | --- | --- |
| Login level | Archives below the static-table cap are raised to the cap and saved, new archives start at the cap, and missing tables fall back to a local default | Yes |
| Character level-up | Level-up costs are waived by local convention, and leveling still works when the level table is missing | Per level-up flow |
| Exploration progress | Scene-progress replies fill exploration scenes to full in the response copy | No progress-map write |
| Area seeds | Unstored areas reply as unlocked at a default level, with stored entries overriding the seed | No |
| Manual flags | Missing flags are filled as discovered in the response copy | No |
| Direct purchase | Order creation simulates delivery directly, and a disabled switch rejects ordering | Per order flow |
| Supply mail | First entry injects all-items supply mail, while a disabled switch falls back to a single welcome mail | Mail written |
| Shop unlock | One shop type takes the memorial unlock branch and writes unlock marks | Yes |

A regular server with the memorial switch off must re-check every row: no level raise, seeds back to closed, no progress or flag backfill, orders rejected, and supply mail replaced by the welcome mail

## Atomic Counters and Read-Only Indexes

- Metrics counters: packet totals and movement-sync volumes use atomic counters, so stats reads do not take a business lock and console queries do not stall critical sections
- Read-only registry: the descriptor map is built once at startup and only queried at runtime, so concurrent readers need no lock
- Read-only static tables: `gamedata.Tables` indexes are built at startup and read-only afterwards, business code reads through lookup helpers, and any new process-wide cache must bring its own synchronization
- Boundary check: a lookup followed by a state mutation inside one section counts as a write path, so take the player lock first, and do not pair bare reads with bare writes

## Checklist for New Write Paths

For every new handler that mutates player assets or cross-player shared state, confirm each item:

1. Does it need the player shard lock, and does any cross-player case go through ascending paired locking
2. Does it touch inventory, and if so is `invMu` taken after the player lock through locked or self-locking variants
3. Are charge and grant ordering written down, with the refund, rollback, and advancement for each failure point
4. Does the request need a business ledger against repeats, with key checks and writes inside one critical section
5. Which `player_kv` namespace does the state land in, what restores it after restart, and is the path durable or memory-only
6. Are all broadcasts and sends outside critical sections, and can a slow peer stall this path
7. Has each memorial branch been re-checked: level raise, area seeds, backfill, free orders, supply mail, and unlock switches
8. Are duplicates and taken-over sessions already stopped by the three pre-routing gates, with no new entry bypassing them
