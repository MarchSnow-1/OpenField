<div align="center">
  <h1 align="center">
    <!-- <img src="icons/icon.png" width="256" alt="icon"/><br/> -->
    OpenField
  </h1>

  <p>
    A high-performance <strong>OverField</strong> server implementation written in <strong>Go</strong>
  </p>

<!-- Badges -->

![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blue?style=for-the-badge)
[![License](https://img.shields.io/github/license/MarchSnow-1/OpenField?style=for-the-badge)](LICENSE)
[![GitHub Last Commit](https://img.shields.io/github/last-commit/MarchSnow-1/OpenField?style=for-the-badge)](https://github.com/MarchSnow-1/OpenField/commits/main/)
![GitHub Repo stars](https://img.shields.io/github/stars/MarchSnow-1/OpenField?style=for-the-badge)

[English](README.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

</div>

---

## Disclaimer

> [!IMPORTANT]
> This project is not affiliated with or endorsed by OverField / INUTAN / NEKOTAN / Sichuan Xingqiling Information Technology Co., Ltd.

Please note:

- This project targets OverField's network protocol and provides a compatible external server without modifying the game itself
- This project is for personal study only; it must not be used for commercial operation or for running a monetised private server
- This project ships and provides no third-party game data, and all rights remain with the rights holder
- The project is provided "as is", with the developers and contributors making no warranty of any kind; any consequences of using it rest with the user

**By using this project you confirm that you have read, understood, and accepted the statements above**

## About

OpenField is a **standalone server** that speaks the OverField network protocol

It is developed independently against the network protocol of the OverField Global Steam client, and it does not modify the client

### Current Compatibility Targets

- Game version `2026-10-24-12-00-58`
- Resource version `2026-11-25-17-28-12`

## Feature Coverage

### 🛠️ Partially Implemented (WIP)

Character progression, gear progression, gacha and turntables, shops and gift packs, dungeons and abyss, open-world exploration and gathering, life skills, housing and furniture placement, garden likes, text chat, stickers, single and multiplayer actions

### ✅ Fully Implemented

Login, character selection, team setup, entering scenes, movement within scenes, inventory and storage, mail, photo wall, blessing tree

### ❌ Not Yet Implemented

Past events, sign-in and activities, daily and weekly quests, main story and commission quests, pets, multiplayer minigames

> [!NOTE]
> This list is incomplete; issues and pull requests that fill the gaps are welcome

## Running the Server

### 0. Prepare an External OFPD Container

OpenField does not bundle protocol data and refuses to start without an external OFPD container

1. Download the prebuilt binary for your platform from [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) (see [OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser))
2. Run it locally against your client directory to generate `tables.ofpd`:

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

3. Place `tables.ofpd` in the OpenField working directory, or specify a custom path; lookup priority is `-tables` > `server.tables_path` (`configs/config.yaml`) > `./tables.ofpd`

> [!NOTE]
> Check the corresponding [Release](https://github.com/MarchSnow-1/OpenField/releases) notes for the required OFPD version<br>
> If building from source, see `ContainerFormat` in [protocoldata/protocoldata.go](protocoldata/protocoldata.go#L51)<br>
> Format details and `cmd/ofpack` usage are in [protocoldata/README_en-US.md](protocoldata/README_en-US.md)

### 1. Launch

On any machine with Go installed:

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

If you are using a Release build, run the downloaded binary instead

Example (Windows):

```pwsh
.\bin\openfield.exe -tables .\tables.ofpd
```

Output like the following means the server is listening on the corresponding ports:

```
2026/11/30 00:52:04.123456 [dispatch] HTTP server listening on 0.0.0.0:18881
2026/11/30 00:52:04.123456 [dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
2026/11/30 00:52:04.123456 [log-tcp] TCP server listening on [::]:21001
2026/11/30 00:52:04.123456 [game-tcp] TCP server listening on [::]:11001
```

The `dispatch` HTTP interface on `18881` serves the game launcher with endpoints such as `client_hot_update` and `get_login_url_list`

The HTTPS OAuth port on `443` serves the same routes over TLS and is mainly called by the WebView login window. It is optional: when the certificate fails to load it is disabled and `18881` is unaffected

`log-tcp` on `21001` is the client log upload channel and is not required

`game-tcp` on `11001` carries the game traffic and is the main connection

### 2. Create an Account

The server opens an interactive console once started; enter:

```
account create
```

Follow the prompts to enter an email and password. These are the credentials the OAuth window uses to sign in

### 3. Connecting

Point the client's Dispatch domain (`dsp-global-of.inutan.com`) and SDK login domain (`sdkapi-of-global.inutan.com`) at the IP of the machine running the server

Both ports are hard-coded in the client's request URLs, so the server must keep `18881` and `443`. Changing ports requires an extra forwarding layer in front

> [!TIP]
> You can run a process-level proxy on the client side, importing a trusted root certificate and intercepting traffic to redirect it

Then add the following to the server configuration and restart:

```yaml
dispatch:
  listen_addr: "0.0.0.0:18881" # HTTP interface for login and notices
  oauth_listen_addr: "0.0.0.0:443" # HTTPS port used by the login window
  public_gate_ip: "IP of the machine running the server" # game address handed to the client
  public_log_ip: "IP of the machine running the server" # log upload address handed to the client
  tls_extra_hosts: # extra hosts and IPs appended to the self-signed certificate SAN; use the domain the client actually visits, otherwise the certificate keeps only its default SANs and an unpatched client refuses to connect on a hostname mismatch
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts: # domains allowed to receive the callback and its credentials
    - "sdkapi-of-global.inutan.com"

gateway:
  listen_addr: "0.0.0.0:11001"      # main game connection
  log_listen_addr: "0.0.0.0:21001"  # log upload port
```

On first startup, the server generates a self-signed certificate at `./data/tls/server.crt`. Install it into the client device's Trusted Root Certification Authorities store, otherwise the HTTPS login window will refuse the connection

If you change `tls_extra_hosts` later, delete the old files under `./data/tls/` and restart the server so the certificate is regenerated

## Configuration

See the example configuration at `/configs/config.example.yaml` in the repository root

### About `oauth_callback_hosts`

When the client launcher opens the login page it carries a callback URL pointing at the official SDK domain

The server only allows loopback addresses by default, **so this domain must be configured**; otherwise the login page returns `400 untrusted redirect url`

### Redemption Codes

Redemption code rewards are configured server-side. Add the following to the server configuration:

```yaml
commerce:
  redemption_code_reward:
    - { item_id: 101, count: 100 }
```

Change the item ID and count directly as needed

## Development & Troubleshooting Tools

### Packet Logging Scope

By default the server logs only key business packets, covering login and logout, scene and world switches, chat, chest opening and gathering, shop purchases and gacha, task and reward claims, and friend write operations

Heartbeats, movement sync, client log uploads, and high-frequency read requests stay silent in default mode

Start with `-debug` when the full packet trace is needed

### Decoding Wireshark Captures

Reassembles TCP streams, unframes packets, decompresses and deserialises automatically, then emits structured JSONL:

```bash
go run ./cmd/ofdecode \
  -pcap "./data/captures/example.pcapng" \
  -out "./data/captures/example.jsonl"
```

`-desc` is required and accepts either an OFPD container or any `net_full_descriptor_set.bytes`, so captures from another version can be decoded with that version's descriptors

Passing `-redact` scrubs credential fields, so captures can be shared safely while debugging

## Project Documentation

- **User Guide** (setup, configuration, client connection, console commands, troubleshooting): [docs/guide/README_en-US.md](docs/guide/README_en-US.md)
- **Developer Documentation** (code-mirrored architecture, protocol index, and module specs): [docs/README_en-US.md](docs/README_en-US.md)

## Feedback

Issues are welcome

You can also join the [Discord](https://discord.gg/vY23XCEcK5) to chat

When reporting a problem, please include **the server console output** and **a screenshot of the client**

## Acknowledgements

See [Acknowledgements](docs/00-overview/acknowledgements_en-US.md)
