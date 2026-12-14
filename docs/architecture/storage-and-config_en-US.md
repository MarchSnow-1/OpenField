# Storage and config: startup constants and the main writable layer

Config is read once at startup and injected into each module, then stays read-only. Storage is the persistence layer of the process, and the two stop reading each other after the handoff at assembly.

Three things explain most behavior on this line: YAML overrides keys that are written, dialect differences converge into five statements, and the login self-check converges legacy saves instead of acting as a migration framework

## Defaults first, YAML overrides written keys

`config.Load` in `internal/config/config.go` builds a full `config.Default()` instance first, then unmarshals YAML into that instance.

Unwritten keys therefore keep their code defaults, while written keys replace them wholesale, including values that look meaningless such as zero. Writing `false` or an empty string does not mean fall back to the default; getting the default mainly means deleting the key. This is the most common config misjudgment.

Loading has four main outcomes, and failures do not return a half-filled config:

| Case | Result |
| --- | --- |
| Empty path or missing file | Returns the default config with no error |
| Other read errors or YAML syntax errors | Returns no config plus a wrapped error, and startup stops |
| Invalid scene culling parameters | Returns no config plus a validation error, with no fallback to defaults |
| Read, parse, and validation all pass | Returns the config overridden by YAML |

Validation is deliberately narrow: `config.Validate` mainly checks that the culling radius is positive and the peer cap stays within its allowed range, while other semantic clamping belongs to consumers. For example, the scene sync rate is clamped to a legal range only when the engine is constructed, so a config that loads successfully does not guarantee every value is used as written.

Unknown keys are not rejected, because loading uses a decoder without strict field checking, and a misspelled key is silently dropped. When an edit changes nothing, check key spelling and section nesting before suspecting logic.

Config has no hot reload, and the main write-back after startup is the console language: `config.SaveConsoleLanguage` in `internal/config/config_save.go` edits only `console.language` through YAML nodes, preserves comments and field order, adds a missing section or key, and replaces the file atomically through a temp file in the same directory. On failure the current session keeps the new language with only a warning.

Language priority is runtime command over config value over the `en-US` default, empty or unsupported values fall back to `en-US`, and hyphenated language tags are the recognized form

## Config sections split by who decides, not by file

Sections are grouped by who makes which decision at what moment, not by file layout:

- `server` decides identity and the static data source. Region, server ID, and program and patch versions live here, `config.ServerConfig.CurrentVersion` joins versions with an underscore when the patch is non-empty, and the tables path is a candidate source
- The tables path priority is the `-tables` command flag over `server.tables_path`. When both are empty, startup is refused; a non-empty path that fails to read stops startup with no fallback to empty tables. See the protocol and container doc for details
- `dispatch` decides the world handed to the client. Listen addresses and the public gateway addresses sent to clients are two separate value sets, so listening correctly while publishing wrongly produces a server that runs but cannot be reached, and resource URLs are rewritten for loopback request hosts
- `gateway` decides transport and sync cadence. It covers the compression threshold, read timeout, scene sync rate, and the culling switch, where disabling culling puts every moving player into each sync packet and enabling it culls by radius and per-packet peer cap
- `storage` is a pass-through into the store layer. Driver name, DSN, and pool parameters are mapped by the assembly layer into the store's own config struct, and the config package does not open a database
- `gameplay` currently gates the memorial supply mail, and disabling it stops the all-items mail from being injected on first login
- The three code rewards under `commerce` do not come from client config tables. Entries with a zero item ID or a non-positive count are skipped, having no valid entry rejects the redemption, and changing rewards means editing config rather than static tables
- `permission` is the startup preset list. It is granted the root node one by one after storage opens, a single failure only logs without blocking startup, and an empty list can still be granted later through console commands
- `log`, `console`, and `update_check` are operations and process-level switches. Update check has an enable switch, its check URLs live in code and accept no config, and an unknown version prints a hint regardless of the switch

The minimal startup key shape looks like this, and keys not listed keep their code defaults:

```yaml
server:
  tables_path: "./tables.ofpd"
  memorial_mode: true
dispatch:
  listen_addr: "0.0.0.0:18881"
  oauth_listen_addr: "0.0.0.0:443"
  oauth_callback_hosts: ["example.com"]
  public_gate_ip: "127.0.0.1"
  public_gate_port: 11001
gateway:
  listen_addr: "0.0.0.0:11001"
gameplay:
  memorial_supply_mail: true
```

## Assembly order decides when config takes effect

Assembly completes at the process entry in a fixed order, and understanding the order explains which failures block startup:

- Config loads first. A load failure stops startup immediately, so every later module receives the same pointer
- Storage opens next. Connectivity probing and schema creation complete inside the open call, any failure closes the connection and propagates upward, and no half-open state is left behind
- Preset admin grants and token layer assembly happen only after storage is ready. Reversing this order would write grants into a store that is not ready
- After the engine receives config, storage, and the static table indexes, it reads config without mutating it. The config object has no lock and no replacement mechanism, and direct field mutation appears mainly in tests that build snapshots
- Console language write-back is one exception. Success affects the next startup, while failure leaves the current session and the next startup on different languages

## The Store interface compresses dialect differences into five statements

`store.Store` in `internal/store/store.go` aggregates the account, player profile, and key-value archive interfaces. The shared implementation in `internal/store/sqlstore.go` depends on `database/sql` and leaves five difference classes to a dialect interface: schema creation, profile upsert, key-value upsert, ID allocation, and cascading deletes.

Table and column names stay identical across dialects, leaving mainly column types, upsert syntax, and ID retrieval as differences. Upper layers in `internal/game` and `internal/dispatch` depend only on the interface without seeing statement text.

Drivers dispatch through a registry. `store.RegisterDriver` and `store.Open` look up the trimmed lowercased name, an empty name means `sqlite`, and an unregistered name returns an error. Both `sqlite` and `mysql` link and register themselves through blank imports in their own source files.

Opening also checks for a reserved ID at startup, and if the account table already holds the ID reserved for the built-in virtual friend, opening fails so real accounts and the built-in friend do not share that number.

Transactions appear on two main paths, as shown below, while other writes are single statements or read-then-write sequences:

| Path | Transaction and retry behavior |
| --- | --- |
| Create account | Allocates an ID and inserts the account inside one transaction, retrying with backoff on ID conflicts or a busy database up to a bounded attempt count that context cancellation can stop |
| Delete account | Deletes key-value rows, the player profile, and the account itself in that order inside one transaction, and does not roll back or recycle the ID sequence |
| Update token and password | Reads before writing outside any transaction, so the concurrency window relies on the unique constraint and caller ordering as backstops |

Missing records map uniformly to `store.ErrNotFound`. Password hashes arrive precomputed from the caller, the store layer does not touch plaintext, and hash format and verification timing belong to the token layer in `internal/dispatch`.

## Actual differences between the two dialects

| Branch point | SQLite | MySQL |
| --- | --- | --- |
| Default DSN | Falls back to a local file path when empty | Errors when empty, so the DSN is required |
| Default pool | One open and one idle connection, serializing writes | Thirty-two open and sixteen idle connections |
| Connection parameters | Appends WAL, busy timeout, foreign keys, and immediate transaction locking to the DSN | Appends nothing, leaving everything to the DSN and server settings |
| Column types | Loose integer and text types | Unsigned integers and variable-length strings with a fixed engine and charset |
| Empty-token uniqueness | A partial unique index constrains non-empty tokens only | A generated column maps empty strings to null before the unique index applies |
| ID allocation | Updates the sequence and returns the new value directly | Updates the sequence, then queries the sequence value once more |
| Upsert syntax | Native on-conflict update syntax | Native on-duplicate-key update syntax |

The immediate transaction lock deserves its own note: SQLite deferred transactions often hit a busy error when upgrading to a write lock. Taking the write lock at transaction start stacks on top of single-connection serialization, and long transactions should not do slow work while holding it.

## Four tables and the key-value naming convention

The four tables have clearly divided duties: `accounts` holds login identity and the current token, `uid_sequence` is a single-row ID sequence, `players` holds queryable profile columns plus extended profile data, and `player_kv` holds the rest of gameplay state.

`players` has one row per player, with defaults backstopping hot columns and an empty-object JSON default as the extension escape hatch. Most gameplay progress lives as whole JSON blobs in `player_kv`, whose contents the store layer does not interpret and only locates by primary key for whole-blob reads and writes.

The `player_kv` primary key triple makes up the whole convention, and a full key reads in three parts:

| Part | Meaning |
| --- | --- |
| `player_id` | The player ID, deliberately zero for global rows such as shared photos |
| `namespace` | The system domain, such as inventory, characters, equipment, mail, or world |
| `k` | The slot name inside the domain, conventionally a versioned name plus a `_json` suffix for whole-state blobs |

Naming lives with callers and the store layer validates none of it. Renaming a slot means a new archive with no automatic migration, and version suffixes make up the main migration mechanism.

For example, a second-version state name and a second-version mail name both read and write under the new key while the old key is simply left behind. Client archives use a dedicated reserved namespace with client-supplied keys written when non-empty. Server gameplay domain names are maintained as constants by each handler, and a new gameplay system follows the convention by claiming one namespace and one versioned slot while keeping its reads and writes inside its own handler

Existing domains take two shapes in the main:

- A single whole-state slot carries the entire progress tree
- Multi-part state splits slots per subsystem, with inventory and character equipment using separate list slot names, gacha keeping both a state slot and a history slot, mail and vitality purchases each owning one slot, and the login date tracked in its own small namespace

The date slot value is a date string rather than a timestamp. Whether a new day has arrived is decided by the login caller after reading it, while the store layer round-trips the whole string.

Data aggregated across players should not be forced into a player namespace. Photo sharing uses player zero plus a fixed slot name as a global singleton, and readers meeting the zero row should know it is a deliberate convention rather than dirty data. When adding new global data, think first about whether it should also borrow this zero channel.

Whole-blob read-modify-write has a price to remember: concurrent writes to the same key settle on whichever statement executes last, the store layer has no per-player lock, and serialization comes from caller-side player locks or inventory mutexes. Writing a domain key directly while bypassing its caller invites data races.

The store layer stamps updated-at with the current unix second on every write, so callers do not maintain it themselves.

User archives at the interface layer converge to this one whole-blob call group, with missing keys treated as empty:

```go
raw, err := st.GetArchiveKV(ctx, userID, "inventory", "items_json")
if errors.Is(err, store.ErrNotFound) {
    raw = ""
} else if err != nil {
    return err
}
return st.SetArchiveKV(ctx, userID, "inventory", "items_json", raw)
```

## The login self-check converges data without being a migration framework

`repairPlayerDataOnLogin` in `internal/game/player_selfheal.go` runs before login main-data assembly. It returns immediately for a zero player ID or a nil profile, then runs load-time repairs in a fixed order, and each segment writes back only on an actual change and logs with a repair marker:

- Channel repair runs first. A non-home scene whose channel equals the player ID or exceeds the lightweight public-channel bound falls back to channel one and saves the profile, while home scenes legitimately allow the channel to equal the owner ID and are exempt
- World-extension residue cleanup drops riddle and flag IDs absent from config plus gather weapons valued at zero. Cross-scene progress with legal config survives because filtering happens at snapshot assembly. When config tables or row sets are missing, config-based deletion is skipped so a whole archive is not mistaken for invalid IDs
- Challenge-star migration recomputes stars from best millisecond times and mainly raises them, skipping once the stored version reaches its gate. Older archives mixed a three-star fallback into the same field, so an overwrite-style recompute would wrongly lower stars, making the incremental raise deliberate
- A dye pity counter above the current threshold resets to zero rather than clamping to the threshold. Legacy counters above the gauge maximum overflow the client display, and resetting restarts accumulation from empty
- Weapon reference alignment runs under the inventory mutex. A preset pointing at a missing or foreign weapon is rewritten to the worn weapon when that character already wears one, and a preset pointing at an unclaimed idle instance claims it by filling the wearer when no other character references it. Neither branch creates weapon instances

This repair has three boundaries:

- It runs on the login load path, so archives that do not log in are not repaired as a side effect
- Profile and character save errors in the channel and weapon branches are discarded, admitting that a failed repair simply retries at the next login, so every segment is a repeatable deterministic computation rather than a one-shot script
- Config-dependent cleanup yields to data preservation when tables are missing, preferring leftover residue over deleting legitimate progress

New legacy deviations should be added as a new segment in this pattern instead of changing the order of existing ones.

For how transport and the external container are affected by config, see [Protocol and container](protocol-and-ofpd_en-US.md), and for the global layering see [Architecture overview](overview_en-US.md)
