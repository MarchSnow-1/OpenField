# OpenField Global Conventions

> Source files: Entire repository (`cmd/`, `pkg/`, `protocoldata/`, `internal/`)
> Baseline commit: `fbe8751`
> Last verified: 2026-12-03

## 1. Lock Ordering Rules

| ID | Rule | Scope / Exceptions | Basis |
| --- | --- | --- | --- |
| L1 | `PlayerLockTable` indexes 64 `sync.Mutex` locks by `pid&63`; the same player shares one lock, while different players run concurrently sharded by the low 6 bits | The lock table is zero-value initialized and is not persisted; when `playerLocks == nil`, `lockPlayer` skips | `docs/internal/game/social-minigame-and-ability_en-US.md:238`, `:243`; `docs/internal/game/engine-and-login_en-US.md:53` |
| L2 | `LockPair(a,b)` first takes `sa=a&63` and `sb=b&63`, acquires in ascending shard index order, and acquires only once when `sa==sb`; `UnlockPair` releases in reverse order | Cross-player two-player operations, such as housing furniture placement | `docs/internal/game/social-minigame-and-ability_en-US.md:239-242`; `docs/internal/game/garden-life-pet_en-US.md:399` |
| L3 | `lockPlayer(pid)` is taken before `invMu`, and released in the opposite order | Shop, gacha and progression redemption paths; no path that takes `invMu` before the player lock was found in the text | `docs/internal/game/inventory-shop-gacha_en-US.md:254`; `docs/internal/game/progression-and-quest_en-US.md:296` |
| L4 | `lockGardenPlayers(pid, ownerPID)` is taken before `invMu`, and broadcast after release | 1681 placement, 1683 take-back, 2507 in-hand, departure cleanup; 1693 like uses `lockPlayer` → `invMu` | `docs/internal/game/garden-life-pet_en-US.md:391-395` |
| L5 | Functions that acquire `invMu` themselves (`ConsumeItem`, `GrantItem`) are not placed in a critical section that already holds `invMu`; when the lock is already held, use `consumeItemLocked`, `claimOnceLocked`, `claimMarkedLocked` | `advanceAchievements`, `ensureDefaultEquipment`, `ensureDefaultWeapon` require the caller not to hold `invMu` on entry | `docs/internal/game/world-dungeon-explore_en-US.md:376-378`; `docs/internal/game/characters-and-equip_en-US.md:322`; `docs/internal/game/progression-and-quest_en-US.md:294` |
| L6 | 1833/1837 two-phase deduction: check and release `invMu` → `ConsumeItem` → re-acquire the lock and re-check the gap state → if the state has changed, refund via `GrantItem` | Used only for this group's deduction chain | `docs/internal/game/world-dungeon-explore_en-US.md:379` |
| L7 | Paths that do not use `lockPlayer`: equipment and dyeing use only `invMu` (whether intentional is pending confirmation); 1051/1621 queries take no lock; 1803, achievement backfill and similar run only within `invMu` | The difference from L3 must be distinguished by the specific handler | `docs/internal/game/characters-and-equip_en-US.md:311`, `:338`; `docs/internal/game/activity-and-commerce_en-US.md:420`; `docs/internal/game/progression-and-quest_en-US.md:294` |
| L8 | Gomoku bet deduction is performed outside `GomokuManager.mu`; after deduction the board lock is re-acquired for re-check, and the bet is refunded if the re-check fails | Avoids lock-order inversion from calling `ConsumeItem`, which acquires `invMu` itself, while holding the board lock | `docs/internal/game/social-minigame-and-ability_en-US.md:269` |
| L9 | Network sends and broadcasts are performed after unlocking | Area state, notifications, 1016 seat changes and departure cleanup all follow this order | `docs/internal/game/world-interact_en-US.md:245`, `:284`; `docs/internal/game/world-dungeon-explore_en-US.md:380` |

## 2. Idempotency and Dedup Rules

| ID | Rule | Basis |
| --- | --- | --- |
| D1 | `SeqDeduper` keeps the most recent 100 `seq_id` values, matching the client's `MAX_CLIENT_RESEND_NUM`; `pid==0` or `seqID==0` do not participate; 1001/1003/1005/1007 do not go through dedup; `OnPacket` calls `CheckAndMark` before routing and discards on a hit | `docs/internal/game/social-minigame-and-ability_en-US.md:249-257`, `:281`; `docs/internal/game/engine-and-login_en-US.md:579-586` |
| D2 | Takeover is determined as `HasSession(pid) && (clientSeq > 0 \|\| serverSeq > 0)`; when false, `Clear` the window and have the client re-run 1005; a new session calls `Clear` only when `onlineByPID` belongs to the current session or no session is online | `docs/internal/game/social-minigame-and-ability_en-US.md:255`; `docs/internal/game/engine-and-login_en-US.md:582-584` |
| D3 | Under the reward-claim ledger `claims`, write `true` keyed by business key; the daily key is `<key>:<YYYY-MM-DD>`; a repeated claim returns `StatusCode_REPEAT_GET_REWARD` | `docs/internal/game/activity-and-commerce_en-US.md:91`, `:442`, `:529`; `docs/internal/game/progression-and-quest_en-US.md:387` |
| D4 | The checks and writes of the one-time ledgers `ClaimedBoxes`, `DungeonTaskClaimed`, `AbyssClaimed`, `BossRushClaimed` are placed in the same `invMu` critical section; repeated requests grant no further reward | `docs/internal/game/world-dungeon-explore_en-US.md:398`, `:337` |
| D5 | MP settlement is double-guarded by `room.Settled` and `team.settledRooms[room.RoomID]`; starting another round is refused while `Room` / `SettledRoom` are not cleared | `docs/internal/game/mp-and-photo_en-US.md:392`, `:403`, `:416` |
| D6 | The order of delivery and ledger writing differs by flow: 1125 calls `saveMails` before `GrantItemsBatch`; 2602 writes the count before delivery and rolls back on failure; `claimProgressionGrantLocked` is `grant()` → `mark()` → `saveProgression` | `docs/internal/game/activity-and-commerce_en-US.md:405`, `:446`; `docs/internal/game/progression-and-quest_en-US.md:339`, `:352`, `:303-305` |
| D7 | On deduction failure, return immediately: no delivery and no advance of the purchase count or pity; session closing relies on `closeOnce` to ensure `conn.Close()` and `writeDone` execute only once | `docs/internal/game/inventory-shop-gacha_en-US.md:258-259`; `docs/internal/netx-and-dispatch/netx_en-US.md:159`, `:277-278` |

## 3. Persistence Principles

| ID | Rule | Basis |
| --- | --- | --- |
| S1 | The primary key of `player_kv` is `(player_id, namespace, k)`; namespace and key are noted in the form `namespace/key`; `GetArchiveKV` / `SetArchiveKV` are the unified business-side entry points | `docs/internal/config-and-store/store_en-US.md:187-212`; `docs/internal/game/engine-and-login_en-US.md:75` |
| S2 | Persistence list: `progression/state_json`, `inventory/items_json`, `shop/buy_counts_json`, `gacha/state_v2_json` and `gacha/history_json` (truncated to the last 500), `world/state_json`, `world_ext/state_json`, `abyss_bossrush/state_json`, the `state_json` of `garden` / `life` / `life_social` / `social_ext`, `mail/mails_v2_json`, `energy_vitality/buy_state_json` | `docs/internal/game/progression-and-quest_en-US.md:84-89`; `docs/internal/game/inventory-shop-gacha_en-US.md:51-54`; `docs/internal/game/world-dungeon-explore_en-US.md:103-105`; `docs/internal/game/garden-life-pet_en-US.md:107-115`; `docs/internal/game/activity-and-commerce_en-US.md:103-115` |
| S3 | In memory only, with no persistence key: online sessions and the rejection table, the dedup window, the five maps of `SceneManager`, the seat / campfire / moon-shadow point / weather of `WorldInteractManager`, the teams and rooms of `MPManager`, the Gomoku board | `docs/internal/game/engine-and-login_en-US.md:66`; `docs/internal/game/scene-and-sync_en-US.md:86-87`; `docs/internal/game/world-interact_en-US.md:52`, `:70`; `docs/internal/game/mp-and-photo_en-US.md:159`; `docs/internal/game/social-minigame-and-ability_en-US.md:49` |
| S4 | "save before delivery" is implemented per flow: 1125 calls `GrantItemsBatch` only after `saveMails` succeeds and returns `StatusCode_SYS_ERR` if the disk write fails; 2602 writes the count before delivery; monthly-card and code-redemption flows write the ledger after delivery succeeds, and are not merged into a single order | `docs/internal/game/activity-and-commerce_en-US.md:405`, `:446`, `:384`, `:386-388`; `docs/internal/game/progression-and-quest_en-US.md:339` |
| S5 | Fallback when the store is unavailable or `pid==0`: `commerceLoad` reads `commerceFallback`, `extRouteLoadState` returns an empty map, and world-state writes return directly | `docs/internal/game/activity-and-commerce_en-US.md:78`, `:94`; `docs/internal/game/world-dungeon-explore_en-US.md:107` |
| S6 | Photo metadata is stored as a single JSON in `photo_share/all` of `player_kv`; the binary is written to `photoDir/<code>.webp` | `docs/internal/game/mp-and-photo_en-US.md:160-161` |

## 4. Memorial Server (`MemorialMode`) Behavior Differences Summary

| ID | Module | Behavior | Basis |
| --- | --- | --- | --- |
| M1 | Detection entry | When `e.cfg == nil \|\| e.cfg.Server.MemorialMode` is true, take the memorial-server branch; an empty config is also handled as memorial server | `docs/internal/game/engine-and-login_en-US.md:81`; `docs/internal/config-and-store/config_en-US.md:256` |
| M2 | Login | When an existing profile's level is below `tables.MaxPlayerLevel`, raise it and call `SavePlayer`; a new profile's `initialLevel` takes the cap; fall back to 50 if the table is missing; send 1520 right after 1006 | `docs/internal/game/engine-and-login_en-US.md:82-85`, `:407` |
| M3 | Scene progress | The 1872 response fills the `process` of 8 exploration scenes to `10000`: copy the real progress first, then backfill, without writing `SceneProgressMap` | `docs/internal/game/scene-and-sync_en-US.md:150`, `:266` |
| M4 | Area seed | Unsaved areas are delivered as `Unlock` / level 5 without writing to disk; saved entries override the seed; non-memorial servers keep `Close` / level 0 | `docs/internal/game/world-interact_en-US.md:213`, `:72` |
| M5 | Manual flags | 1861 fills missing `FlagIDs` entries with `1` into a local `statuses`, without calling `saveProgression` | `docs/internal/game/progression-and-quest_en-US.md:250`, `:350` |
| M6 | Monetization | 2102 direct-purchase orders simulate delivery; when the switch is off, return `StatusCode_FAIL` | `docs/internal/game/activity-and-commerce_en-US.md:294` |
| M7 | Supply mail | `gameplay.memorial_supply_mail` defaults to `true`; when `false`, fall back to a single welcome mail; when `e.cfg == nil`, the supply mail is still constructed from the static table | `docs/internal/game/activity-and-commerce_en-US.md:296`, `:496`; `docs/internal/config-and-store/config_en-US.md:258` |
| M8 | Shop | `ShopType == 7` takes the MASTER unlock branch, writes `is_unlock_payment` and `char_achieve_paid`; 1480 reads the unlock state | `docs/internal/game/inventory-shop-gacha_en-US.md:287`, `:328` |
| M9 | Terminology boundary | Source comments contain both "memorial mode" and "memorial server"; documents uniformly write "memorial server (MemorialMode)"; the config item is absent from the three static-table documents, so its behavior is not inferred from them | `docs/internal/game/activity-and-commerce_en-US.md:516`; `.dev/docgen/glossary.md:217-221` |

## 5. Cross-Document Conventions

| ID | Item | Convention | Basis |
| --- | --- | --- | --- |
| K1 | Direction column | Write only "client→server" or "server→client", not `Req (uplink)/Rsp (downlink)` in place of the direction | `.dev/docgen/issues.md:22`; `.dev/docgen/template.md:282` |
| K2 | Line references | `file.go:123`, ranges as `file.go:123-130`; give the full repo-relative path on first mention; do not write `L123` or a local absolute path | `.dev/docgen/glossary.md:273-279` |
| K3 | Config table references | `namespace.subtable`, with no spaces on either side of the dot; data files are written as `X.bytes`; bare names in source are copied verbatim | `.dev/docgen/glossary.md:281-287` |
| K4 | opcode notation | On first mention in the main text, use "number + full message name"; afterwards the plain number; the MsgID column of protocol lists contains only the number | `.dev/docgen/glossary.md:288-297` |
| K5 | Terms and identifiers | Game concepts follow the fixed translations in section B of `.dev/docgen/glossary.md`; identifiers in section A are kept verbatim: do not change `item_i_d` to `item_id`, and do not translate a status code into prose in place of its original name | `.dev/docgen/template.md:368-372`; `.dev/docgen/glossary.md:8-13` |
| K6 | Line-count convention | The header's source coverage uses physical line counts; discrepancies are listed as pending confirmation; this document does not edit the shard documents in return | `.dev/docgen/issues.md:24`; `docs/internal/gamedata-and-protocoldata/gamedata-core_en-US.md:9`; `docs/internal/game/activity-and-commerce_en-US.md:503` |
| K7 | File suffixes | Current shard files have no language suffix; the template writes `*_zh-Hans.md`; the English phase adds `*_en-US.md`; bulk renaming awaits unified handling | `.dev/docgen/issues.md:23`; `.dev/docgen/template.md:4` |
| K8 | Correction boundary | When a discrepancy between a document and the source is found, fix it in passing within the files editable this cycle and note "corrected in passing: docs/..." in the report; for cross-file discrepancies, report to lead only and do not modify beyond scope | `docs/README_en-US.md` section 3; `.dev/docgen/issues.md:1-3` |
