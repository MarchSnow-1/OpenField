# Game Subsystems

This page gathers the business domains outside the core engine and mainly covers their state machines, ledgers, and seams, without enumerating messages (core entry in [Game Core Engine](game-core_en-US.md))
Every domain follows the same shape: load one namespace document from the KV table, validate and mutate under a lock, write the ledger after a successful grant, persist, then reply and emit refresh notices

The main differences cluster in three places: ledger key granularity, lock ownership, and whether granting or marking comes first
These three points are what each subsection aligns on

## World Interaction and Dungeon Exploration

### World Interactables and Seeded Snapshots

`WorldInteractManager` (`internal/game/world_interact.go`) is a per-channel in-memory interactable machine
It keeps seats, campfires, moon spots, emotion moons, studied actions, and weather in process memory, cleared on restart with no recovery

- Chair and vehicle seats share one rule: one seat per player per channel. Sitting on a new seat releases the old chair and vehicle seats inside the same critical section, and taking another player seat fails without touching the existing occupancy
- Campfire placement checks horizontal proximity, and removal is restricted to the owner. Moon spots split by place, remove, and move inside the channel bucket with a count cap, and move is restricted to the host
- Leave cleanup broadcasts with the seats and campfires actually released. Standing up cleans by chair rather than by a possibly mismatched requested seat ID, broadcasting the real seat found by lookup

The scene-entry snapshot assembles in `BuildSceneDataSnapshot`
The order reads in-memory interactables first, then seeds areas, collectibles, and treasure boxes from tables, and finally overlays player saves

- Seeds cache by table instance plus scene ID. Area groups expand from the scene into the area table, collectibles resolve through the area relation table and group by collection category, and treasure box seeds load once
- Unarchived areas emit an unlocked memorial seed without persisting in memorial mode and stay closed otherwise. Archived entries override seeds, and out-of-config archived areas are appended after filtering by owning scene
- Opened boxes follow the scene ledger and echo refresh time. The legacy handbook ledger stays out of the scene snapshot, and collectibles split into collected and uncollected states
- Challenge, riddle, and flag progress filter by config owners mapped back to scenes. Entries without a resolvable owner are omitted from the snapshot without deleting the save, so returning to the original scene still shows the original progress

Area close, unlock, and level-up share one inventory lock
The flow loads the area document, mutates, and saves it back; there is no increment at the level cap or at a zero limit, and unlocking a zero-level area raises it to one (`handleAreaOperate` in `internal/game/area.go`)

### Dungeons, Treasure Boxes, and Challenge Settlement

Dungeon entry writes the active dungeon, return scene and channel, and increments this round entry count under the lock
Spawn prefers the container dungeon row (`handleDungeonEnter` in `internal/game/world_dungeon.go`)

- Normal finish keeps the active dungeon so the player can open the final box inside; sweep clears it. Both paths share a dedup key by dungeon plus entry round, so repeats do not grant twice
- Timer start and end shape elapsed time and star preview on the settlement reply and do not grant directly, since granting goes through the settlement ledger
- Stamina cost splits by dungeon cost mode across entry, first box open, specific box types, and clear. An insufficient balance is rejected at the matching charge point instead of pre-charging and refunding

Treasure boxes are two-phase
Opening rolls and stages the whole reward batch including preallocated equipment instance IDs; pickup banks that exact staged batch exactly once

- Opening allocates weapon and armor instance IDs before replying. Otherwise the client drops equipment entries without instance IDs, and pickup cannot trigger afterwards
- The pickup ledger registers at box granularity, so a box banks once. Repeat opening replies with a repeat-claim status, and scene box open state follows the scene ledger
- Real reward pools resolve through the config chain by location and box type. Missing pools fall back to a preview-derived self-built pool marked in logs, whose random counts and placeholders apply to the fallback alone

Dungeon settlement checks, marks, and persists inside a single `invMu` critical section before releasing the lock (condensed from `handleDungeonFinish`):

```go
e.invMu.Lock()
st := e.loadWorldState(pid)
claimKey := "dungeon-finish:" + strconv.FormatUint(uint64(did), 10) + ":" + strconv.FormatUint(uint64(st.DungeonEnterCounts[did]), 10)
if did == 0 || !claimMarkedLocked(&st, claimKey) {
	e.invMu.Unlock()
	return // Already recorded or no active dungeon: skip write and grant
}
e.saveWorldState(pid, st)
e.invMu.Unlock()
```

Dispatch exploration and interval exploration stamp start and finish in milliseconds, and old second-level saves lift to milliseconds on load
Intervals are discovered after dispatch settlement: unstarted intervals expire by expiry time while running ones claim by finish time
Friend join shortens finish time without changing ownership (`ExploreEntry` and `IntervalState` in `internal/game/world_dungeon.go`)

Abyss and Boss Rush pick the current season by local time, with teams and quest claims deduped by season condition
Friend and server leaderboards currently reply with empty lists and status, an explicit placeholder boundary rather than a real ranking service (`AbyssBossRushState` in `internal/game/abyss_bossrush.go`)

## Characters, Equipment, Outfits, and the Economy Loop

### Characters and Equipment Instances

Character state and equipment instances persist as two KV documents
The character side holds level, star, skills, and three-slot presets; the bag side holds three instance kinds plus a monotonic allocator (`CharacterState` in `internal/game/characters.go` and `EquipBagState` in `internal/game/equipment.go`)

- Character load backfills the starter character and three-slot presets while preserving existing instance IDs. Bag allocation aligns to the current maximum instance ID on load and pre-increments from there, and instance IDs are not recycled
- Level-up sums book-tier experience then settles level by level. Materials aggregate and balance-check before per-item charging; skill-up and strengthen follow the same shape. A missing config rejects without a level change
- Wearing writes the preset and syncs ownership. The scene weapon resolves config ID and star from the active preset; login self-heal realigns existing instances without minting equipment
- Batch disassembly validates the whole request for non-empty, duplicate-free, existing, and unlocked instances first, rejecting as a unit when any check fails. It then removes instances, cleans preset and inscription references, and grants afterwards

Dyeing splits into pending and saved layers
A scheme slot must be unlocked before saving, and saving into a locked slot is rejected outright (`OutfitDyeState` in `internal/game/outfit_dye.go`)

- Color resolution follows three sources: specified color takes priority including pure black, fixed dye takes the config row color, and ordinary dye takes palette or deterministic fallback colors
- The guarantee count covers the random branch. It resets at the threshold so the run lands on the player-chosen palette entry, while specified and fixed colors are not replaced by the guarantee, and emitted counts stay clamped inside the threshold
- Legacy over-threshold counts reset in login self-heal. A successful save clears the matching pending entry and emits pack and scene updates, and copy-dye writes into the same saved scheme structure

### Inventory, Shop, and Gacha

Inventory stores positive balance entries
Loads turn empty and corrupt data into zero, and writes keep entries above zero (`loadInventory` and `saveInventory` in `internal/game/inventory.go`)

- Pack construction branches by item tag. Instance-dependent entries scan persisted instances in reverse for their IDs; parse failures fall back to the base entry alone
- The login push filters equipment-class entries that cannot render statically; without tables, the whole virtual cosmetic batch stays out of the login pack
- Chunked push caps items per frame, and an empty list sends no frame; callers that must preserve login timing send their own empty frame

Granting and charging pick an entry by lock ownership
`GrantItem` and `ConsumeItem` lock themselves, while a critical section already holding `invMu` uses the held-lock variant:

```go
// caller does not hold invMu: the self-locking entry locks, validates, and persists, then pushes after unlocking
ok, err := e.ConsumeItem(pid, itemID, count) // insufficient balance leaves ok false and the balance unchanged
if err != nil { return err }
// caller already holds invMu: use the held-lock variant without re-locking invMu
e.invMu.Lock()
defer e.invMu.Unlock()
if !e.consumeItemLocked(pid, itemID, count) { return false } // insufficient balance persists nothing
```

Shop buying validates the current-period count from the purchase ledger under the player lock
Period keys generate by day, week, and month; a legacy key without a period migrates into the current period on read and writes back, so old counts stop matching next period (`handleShopBuy` in `internal/game/shop.go`)

- The fixed order is limit check, currency charge, grant with its pack frame, purchase-count save, buy reply, then refresh notice. A failed charge neither grants nor changes counts
- Free items skip charging yet still grant and count against limits, and memorial-badge items take the character paid-flag branch instead of ordinary item granting

Gacha charges first and advances pity per draw afterwards
A failed charge advances no pity, writes no history, and grants nothing (`handleGacha` in `internal/game/gacha.go`)

- Each draw decrements the pity remainder first. A zero remainder or a lucky roll takes the big-guarantee branch and resets the remainder to the banner cap, and a not-yet-drawn banner starts at that cap
- A banner stops drawing at its draw cap or outside its time window. History pages newest-first and keeps a bounded tail, and full-pick plus optional-UP each latch once and then refuse
- The full-pick whitelist prefers the optional pool and degrades to the big-guarantee pool plus guarantee character items without config, and surplus copies of max-star characters convert at the granting layer

## Quests, Achievements, Activities, and Commerce

### Quest and Achievement Ledgers

The progression document holds quest states, condition counts, claim ledgers, and daily and weekly reset keys in one blob
Loads reset today and this week by server date (`ProgressionState` in `internal/game/progression.go`)

- Accepting sets in-progress and persists. Advancement scans in-progress quests on talk events and caps counts at config limits; full completion marks done or claimable and auto-accepts the next quest
- Achievement progress rises without decreasing and clamps to the config cap, and first reaches stamp a finish second. Login backfill handles condition types with a clear save source, taking values from one shared snapshot
- Quest, group achievement, single achievement, manual flag, and memorial badge claims all run grant, mark, save in that order. Any failure leaves the ledger untouched, and repeats reply with a repeat status
- Manual flags map three internal states onto two protocol states. List backfill under memorial mode fills missing entries read-only without persisting, and the memorial paid flag is synced in from the shop purchase side

Daily exchange computes per-step costs before checking fragment balance
Blessing stones count as exchanged after a successful grant; success also pushes a fresh daily-task snapshot to refresh the panel (`handleDailyTaskExchange` in `internal/game/progression.go`)

### Activities, Commerce, and Mail

Activity login advancement splits into a daily pool and a cumulative pool
The daily pool completes on every login day; the cumulative pool increments login days after dedup by date key
A failed save cancels the whole init push instead of sending half a burst (`advanceActivityDailyLogin` in `internal/game/activity.go`)

- Login init frames follow a fixed order after main data. Activity windows unify on the forced open window, and a sign sub-config referenced by several activities emits a single panel cycle
- The turntable merges remaining stock before charging and drawing, and any grant failure rejects the batch; records keep a bounded tail. The simplified restaurant exposes buy, recycle, and eat states while mix directly replies closed (`activityTurntableStateKey` in `internal/game/ext_routes.go`)

The four generic channels pick the response ID by channel and the business branch by inner ID
Duration and ready payloads are built by the multiplayer side. Commerce state prefers the KV table, with an in-process fallback table when storage is unavailable (`HandleGeneric` and `commerceLoad` in `internal/game/commerce_generic.go`)

- Month card and redemption codes grant first and mark afterwards, while battle-pass experience buying marks the ledger before replying. Each flow keeps its defined order, with claimed flags blocking repeats
- Redemption input trims whitespace and uppercases before comparison, and a second entry of the same code is treated as used. Inherit and recall codes share the same single-latch shape

Mail states advance among unread, unclaimed, read, and claimed
Reading an unread mail with attachments moves it to unclaimed; reading one without attachments moves it to read
Claiming validates the whole attachment batch before banking (`PlayerMail` in `internal/game/mail_energy.go`)

- Claim handling saves the new state before banking the batch. Expiry judges by send time plus valid days and rides along with delete notices to the client
- A missing mail document rebuilds default supply mails and writes the chunks back; disabled supply or empty tables degrade to a single welcome mail
- Energy and vitality buying indexes the daily tier by today count. Reaching the tier count replies buy-limit; a failed charge does not increment the count, and success increments it and replies the full balance

## Garden, Life Skills, Pets, and Social

### Garden and Life Skills

The garden document co-stores ownership, visitor temporary furniture, and schemes
Placement records the operator ID, taking back checks operator against owner, and handing-area instances survive leave cleanup (`GardenState` in `internal/game/garden.go`)

- Moving placed furniture keeps the original operator ID. Schemes copy host-placed furniture, and applying a scheme replaces the host portion while keeping visitor furniture in place
- Leave cleanup splits visitor-placed furniture by operator and persists it. It broadcasts removals after unlocking and returns an aggregated delta to a still-online leaver
- Genuinely new placements push the count delta and advance the placement achievement; pure moves emit channel updates without achievement credit
- Likes reset the daily count by local date under a daily cap, and records append without echoing the stored time field outside the record channel

Six life professions share one progression document keyed by profession for skills, proficiency, levels, and book counts (`LifePlayerState` in `internal/game/life_skill.go`)

- Crafting aggregates materials and prechecks every balance before charging, then grants the real output afterwards. Failed attempts emit process deltas without touching book counts
- Book and level achievement deltas compute separately, merge, and dedupe. Achievement entries and quest conditions travel on two notice channels, and an empty delta set sends no achievement frame
- Fishing is two-phase: the request validates and charges bait and replies with process data plus cost time. The scheduled result grants on timer fire and not while the player is offline; cancelling closes the pending result with no later send

### Pets, Friends, and Scene Socializing

Pet instances mint by increasing ID
Templates take the smallest legal nature and completeness entries, falling back to defaults without tables (`PetState` in `internal/game/life_pet_social.go`)

- Capture replies with the list and a warehouse-limit notice, and list queries push the limit again. Rename, disassemble, and active-pet switch all mutate the same pet document
- Friend application writes one index on the applicant side and one on the target side. Agreeing writes both friend sets and clears both application indexes, and lists merge sources by type in ascending order
- Search tries an exact ID lookup before scanning account names and nicknames. Blocking makes both sides show the blocked state, and following into another channel branches by online state and relationship (core side in [Game Core Engine](game-core_en-US.md))
- Intimacy gifting charges the item before adding intimacy value and updating the daily counter, so a failed charge adds no intimacy

Scene social poses persist through the scene tables and replay one-to-one to late joiners
Clapping and dice travel as scene broadcasts without persisting (`life_pet_social.go` scene-social handlers)

The wishlist stores shop and grid pointers per entry inside the social extension document
The weekly send count rides along in related replies (`WishListEntry` in `internal/game/social_music_ext.go`)

## Multiplayer Rooms, Photo Sharing, and Minigames

### Multiplayer Rooms and Photo Sharing

`MPManager` (`internal/game/mp_room.go`) keeps teams, rooms, and beacons in process memory
Team and room IDs come from atomic counters, and nothing is restored after restart

- Team creation validates name and mode. A player belongs to one team at a time; invite, kick, and start belong to the leader. Joining syncs the beacon member table
- Beacon placement requires the leader role and presence in the hub scene. Move, call-in, and retrieve advance a small state machine, and retrieval is restricted to solo teams. The member table rebuilds from live members on join, leave, kick, ready, and disconnect
- Readiness refuses writes while a room or settled room exists. Starting requires leader origin, minimum size, and full readiness; after that it creates the room and marks the beacon started
- Room events broadcast to members, and a finish event settles once. After the settled flag latches, repeat finishes broadcast without re-granting; reward queries and exits go through the settled room reference. The room recycles at the last exit, which resets readiness plus beacon state

Leader disconnect dissolves the whole team and clears every member team index
Member disconnect removes that player without touching the rest of the team and syncs the beacon; an emptied room recycles by the same path (`HandlePlayerDisconnect` in `internal/game/mp_room.go`)

Photo sharing writes bytes to files verbatim and metadata to the KV table
Upload order is fixed as magic and daily-quota validation, code allocation, file write, then metadata write (`PhotoShareManager` in `internal/game/photo_share.go`)

- Upload stamps the audit state as passed. Detail reads reply not-exist for audit-failed photos from non-authors, so visibility is judged on the detail side
- Search sorts by upload time descending, re-sorts by likes-based views, then pages, carrying the daily upload limit fields back in every page
- Likes and favorites each keep a player set plus counters. Repeats are blocked by set membership, and cancelling clamps counters at zero
- Delete is restricted to the author and clears memory, file, and every player favorite together. Copy-dye validates the scheme index before counting and writing the target saved scheme, and extra grids accumulate in the counter document

### Commissions, Abilities, and Minigames

Commission crafting wraps the life-craft handler
It snapshots output inventory before crafting and credits positive gains afterwards, so failed crafts do not double-count (`handleLifeCraftTracked` in `internal/game/r4_commission.go`)

- Condition matching requires a commission-type quest in progress, and counts cap at config limits. Full completion marks done with direct claimability
- Ability level-up derives the new level from the server current level plus one and does not take any client-reported level (`handlePlayerAbilityLevelUp` in `internal/game/profile_ability.go`)
- Level-up charges this level cost and claws back the previous level reward item, then writes and persists the new level before granting the new reward item. A mid-flow failure leaves the level untouched
- Badge node activation checks the active set first. Repeats reply success without charging; node rewards grant per node-table row, and nodes without reward rows still activate on cost alone

Online gomoku boards are pure in-memory state
Single-player rewards re-verify the whole client board against a daily ledger cap (`GomokuManager` in `internal/game/gomoku.go`)

- Board state advances idle, ready, playing, and over. Stakes charge before the board lock and refund on recheck failure
- Placement validates turn, coordinates, and empty cell under the lock. Five-in-a-row or leaving ends the game, with settlement and broadcast after unlock. Furniture removal settles the over state without resetting the board
- Instrument play writes instrument and note into scene live state, then broadcasts. Furniture-sourced instruments resolve back to the real item ID first, while hand-held sources treat the instance ID as the item ID (`handleChangeMusicalItem` in `internal/game/social_music_ext.go`)

## Locks, Persistence, and Tradeoffs

- Player shard locks key by low bits of the player ID so same-shard work serializes and different shards parallelize. Pair locking takes shards in ascending order and releases in reverse, and callers agree on lock order before touching ledgers (`PlayerLockTable` in `internal/game/lock_seq.go`)
- Two-phase charging uses compensating rollback. Interval start and gomoku stakes charge outside the business lock, recheck inside, and refund on failure, avoiding lock-order inversion from calling the self-locking inventory entry under a business lock
- Domain documents persist in the KV table by namespace. Empty and corrupt loads backfill defaults instead of erroring, and new domains add a document in the same shape rather than a new table
- In-memory state such as seats, beacons, rooms, boards, and scene live state vanishes on restart, and persisted progress follows saved documents. Reconnect windows and the deduper are process-local as well
- Placeholder replies for abyss and boss-rush ranks and restaurant mix return explicit statuses or empty lists instead of forged results. Wiring a real service later replaces the data source without reshaping the state machine
- Engine dispatch and login sync live in [Game Core](game-core_en-US.md), and global lock ordering lives in [Concurrency and Invariants](concurrency-and-invariants_en-US.md)
