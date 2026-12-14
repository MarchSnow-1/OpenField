# OpenField Documentation Hub

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

This documentation is split by audience into three parts: user guides for users, architecture and design documents for developers, and a standalone acknowledgements page

## User Guides

Start from the [User Guide overview](guide/README_en-US.md) and follow it in order, then jump to the matching chapter for a specific problem

| Document | When to use it | Contents |
| --- | --- | --- |
| [Getting Started and Deployment](guide/getting-started_en-US.md) | Setting up a server for the first time | Downloading and starting the server, preparing the protocol data container, creating the first account |
| [Configuration Guide](guide/configuration_en-US.md) | Adjusting server configuration | Every config section explained, with single-player and multiplayer templates |
| [Client Connection and Multiplayer](guide/client-connection_en-US.md) | Connecting a client to the server | Domain redirection, certificate trust, and port exposure |
| [Console Commands Manual](guide/console-commands_en-US.md) | Day-to-day administration and granting items | Completion, language switching, accounts, granting, teleporting, and permission commands |
| [FAQ and Troubleshooting](guide/faq-troubleshooting_en-US.md) | Resolving errors on your own | Container and version issues, redirection, certificates, and common startup problems |

## Architecture and Design Documents

Written for developers and maintainers; start with the overview for the overall picture, then go deeper into the chapter matching your task

| Document | Contents |
| --- | --- |
| [System Overview](architecture/overview_en-US.md) | System layers, startup chain, ports, and data flow |
| [Concurrency and Invariants](architecture/concurrency-and-invariants_en-US.md) | Global lock ordering, concurrency model, idempotency, and memorial-server differences |
| [Storage and Configuration](architecture/storage-and-config_en-US.md) | Configuration system, the `Store` interface, SQL tables, and `player_kv` conventions |
| [Protocol and OFPD Containers](architecture/protocol-and-ofpd_en-US.md) | TCP framing and Snappy, HTTP Dispatch and OAuth, the OFPD container, and the static table index |
| [Game Core Engine](architecture/game-core_en-US.md) | `Engine` routing and fallback, login handshake, lobby initialization, and scene co-presence sync |
| [Game Subsystems](architecture/game-systems_en-US.md) | Open world and dungeons, characters and equipment, inventory and gacha, quests and activities, commerce, gardens, and multiplayer state machines |
| [CLI Entrypoints and Tools](architecture/cli-and-tools_en-US.md) | The four command-line entrypoints, `pcapreader`, console internationalization, and the tree permission system |

## Acknowledgements

[Acknowledgements](acknowledgements_en-US.md) lives on its own page, thanking every contributor who has helped this project move forward
