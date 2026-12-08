# OpenField Documentation Hub

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

> Source files: Repository documentation index (covering `cmd/`, `pkg/`, `protocoldata/`, `internal/`)
> Baseline commit: `b1de720`
> Last verified: 2026-12-07

This directory holds the Chinese documentation that mirrors the code structure: 21 fragment documents + 3 overview documents (architecture, global conventions, protocol index), with this file as the main entry point

## 1. Suggested Reading Order

| Reader / Scenario | Suggested Order |
| --- | --- |
| Server admins / users | [User Guide](guide/README_en-US.md) (getting started, configuration, client connection, console commands, troubleshooting) |
| First-time readers | `00-overview/architecture.md` → `internal/netx-and-dispatch/netx.md` → `internal/game/engine-and-login.md` → then dive into the corresponding fragment as the task requires |
| Before changing a module | Look up the corresponding fragment under `docs/` directly; paths map one-to-one to code directories (see Section 2) |
| Troubleshooting a protocol issue | `00-overview/protocol-index.md` |
| Writing or maintaining documentation | Sections 3 and 4 of this document → `.dev/docgen/template.md` → `.dev/docgen/glossary.md` → `00-overview/conventions-and-gotchas.md` |

## 2. Complete Directory Tree

### 2.1 Overview

| Path | Coverage |
| --- | --- |
| `00-overview/architecture.md` | Design goals, layering boundaries, startup chain, ports and data flow, module dependency matrix, and reading index |
| `00-overview/conventions-and-gotchas.md` | Global lock ordering, idempotency and deduplication, persistence, a summary of conventions for memorial-mode differences, and cross-document consistency conventions |
| `00-overview/protocol-index.md` | Entry point to the full opcode protocol index (maintained by the protocol-index owner) |
| `00-overview/acknowledgements.md` | Acknowledgements |

### 2.2 Command Line Entrypoints and Shared Packages

| Path | Coverage |
| --- | --- |
| `cmd/entrypoints.md` | The 19-step startup and shutdown chain of `openfield`, `ofdecode` packet decoding, and `ofpack` container packing |
| `pkg/pkg.md` | The responsibilities of `pkg/` (currently `pcapreader`) |

### 2.3 Configuration, Storage, Transport, and Protocol Foundation

| Path | Coverage |
| --- | --- |
| `internal/config-and-store/config.md` | The `Config` structure, default values, YAML loading and validation, 4 ports, and key configuration items |
| `internal/config-and-store/store.md` | The `Store` interface, SQLite/MySQL dialects, 4 SQL tables, and `player_kv` namespace/key conventions |
| `internal/permission/permission.md` | Permission tree nodes, parent-chain checks, grant and revoke, archive KV persistence, and console commands |
| `internal/netx-and-dispatch/netx.md` | TCP frame format, the `flag` bitmask of `PacketHead`, Snappy, sequence numbers, sessions, and outbound queues |
| `internal/netx-and-dispatch/dispatch-and-http.md` | 31 HTTP Dispatch routes, the OAuth callback whitelist, the console, and the `protocol.Registry` codec entry point |
| `internal/console/console_i18n.md` | Console message lookup, Chinese/English entry alignment, language priority, and the `language` command |

### 2.4 Static Data

| Path | Coverage |
| --- | --- |
| `internal/gamedata-and-protocoldata/protocoldata.md` | The OFPD container format, build and decode chain, segment and row-set reads and writes, read-only export, and acceptance checks |
| `internal/gamedata-and-protocoldata/gamedata-core.md` | The `Tables` in-memory index, the 28-step load order of `warm`, missing-table fallback, and accessor conventions |
| `internal/gamedata-and-protocoldata/gamedata-world-life.md` | Indexes of four static table groups: activities, life professions, Laplace Tree node rewards, and scene spawn points |

### 2.5 Game Systems

| Path | Coverage |
| --- | --- |
| `internal/game/engine-and-login.md` | The complete `Engine` route table, login handshake and session takeover, login push sequence, heartbeat, offline handling, and deduplication |
| `internal/game/scene-and-sync.md` | `SceneManager` in-memory channel state, 1203→1206 synchronization, 1208 TOD and time synchronization, and scene snapshot supplements |
| `internal/game/world-interact.md` | In-memory interactables such as chairs, vehicle seats, campfires, moon spots, and weather; area device persistence; and the 1016 seeded snapshot |
| `internal/game/world-dungeon-explore.md` | Collection, treasure chests, dispatch, and interval exploration; dungeon entry and settlement; wishing tree; challenges; and abyss/BossRush |
| `internal/game/characters-and-equip.md` | Character progression and team setup, equipment instances, Poster, outfit dyeing 1645–1656, and lock ordering |
| `internal/game/inventory-shop-gacha.md` | Inventory `items_json` and 1400 shards, shop purchase limits, gacha pity, history, self-selection, and UP banners |
| `internal/game/progression-and-quest.md` | Quests, achievement groups, manual flags, supply boxes, character commemorative medals, and the progress and reward-claim ledger for sign-in and battle pass |
| `internal/game/activity-and-commerce.md` | Activity login initialization, four Generic channels, monetization state flow, mail, and stamina/vitality purchases |
| `internal/game/garden-life-pet.md` | Housing furniture placement and schemes, life skills and fishing, pets, friends, name cards, and scene social features |
| `internal/game/mp-and-photo.md` | MP team/beacon/room state machines, in-match settlement and disconnect cleanup, and photo sharing 2551–2564 |
| `internal/game/social-minigame-and-ability.md` | Instrument playing, Gomoku, the `lock_seq.go` lock table and deduper, delegate quests, abilities, and ability badges |

## 3. Documentation Maintenance Convention

| No. | Convention |
| --- | --- |
| 1 | Read before changing: before touching the code of a module, first read the corresponding fragment under `docs/` |
| 2 | Update docs with code: whenever an opcode, field, configuration-table dependency, state machine, lock ordering, or `MemorialMode` behavior is added or changed, update the corresponding document in the same change |
| 3 | Verification and correction duty: when reading code reveals a discrepancy between a document and the source, fix it in passing and note "corrected docs/... in passing" in the report; discrepancies outside the scope of the current change are reported only, without unauthorized modification |

## 4. Documentation Writing Standards

### 4.1 Chapter Template

A fragment document has a fixed 7 chapters; copy the titles verbatim, add none, remove none, and keep their order: `1. Module Purpose and Responsibility Boundaries`, `2. Core Data Structures and Persistence`, `3. Protocol and Entry Point List`, `4. Configuration Table Dependencies`, `5. Key Call Chains and State Machines`, `6. Concurrency, Lock Ordering, and Invariants`, `7. Related Tests and Acceptance Commands`

### 4.2 Terminology Conventions

Identifiers, status codes, enums, field names, configuration table names, message names, function names, file paths, and MsgIDs are kept as-is per Section A of `.dev/docgen/glossary.md`; game concepts use the fixed translations in Section B; the formal wording of this table is covered in Section 5 of `00-overview/conventions-and-gotchas.md`

### 4.3 Citation Format

| Object | Format | Example |
| --- | --- | --- |
| Source location | `filename:line`, use a hyphen for ranges, give the repository-relative path on first mention | `internal/game/engine.go:366`, `engine.go:366-1049` |
| Configuration table | `namespace.subtable`, write data files separately as `.bytes`, copy bare names from source as-is | `MoonStone.StoneUnlockData`, `Gacha.bytes` |
| opcode | On first mention in the text, use "number + full message name"; later mentions use the number alone | `1203 PlayerSceneSyncDataReq`, `1206` |
| Direction column | Write only "client→server" or "server→client" | See Section 5 of `00-overview/conventions-and-gotchas.md` |

The three overview documents in this directory are indexes and distillations; for details, refer back to the corresponding fragments; the line numbers in tables refer to the physical line numbers of the fragment documents themselves

## 5. Current Status

| Item | Status |
| --- | --- |
| Chinese version | 21 fragments + 3 overviews completed |
| English version | After the Chinese version is finalized, add `*_en-US.md` section by section according to the template |
| Three-line header metadata | Leave the values of "Source files / Baseline commit / Last verified" empty; after the git reset, fill them in together based on the actual line counts and the new commit, see `.dev/docgen/header_original.md` |
| Body line numbers | After the git reset, these need to be reconciled again, see `.dev/docgen/header_original.md` |
