# Getting Started and Deployment

This guide walks through everything needed for a first OpenField run, in order: getting the program, generating `tables.ofpd`, starting the server, and creating your first account

Once the server is running, continue with [Client Access and Connectivity](client-connection_en-US.md) to connect a client

## 1. Before You Start

### 1.1 Choose How to Run

| Method | Best For | Requirements |
| --- | --- | --- |
| Prebuilt Release package | Running a server directly without a development environment | Download the archive for your platform from [OpenField Releases](https://github.com/MarchSnow-1/OpenField/releases) and extract it |
| Running from source | Modifying code or tracking the latest commits | Go (version per `go.mod`), Git, and the repository source |

> [!NOTE]
> Release archives contain only the server binary. To customize configuration, get `configs/config.example.yaml` from the repository

### 1.2 Prepare an External `tables.ofpd`

OpenField does not bundle protocol data and exits with an error when no usable external OFPD container is available

1. Go to [OFPD-Parser Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) and download the parser for your platform
2. Point it at your local game client directory to generate `tables.ofpd`:

Windows (PowerShell):

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

Linux / macOS:

```bash
./ofpd-parser -client "/path/to/OverField" -out ./tables.ofpd
```

3. Place the generated `tables.ofpd` in the working directory where you start the server, or specify its path with a flag or configuration value

The container path is resolved in this order:

| Priority | Source | Description |
| --- | --- | --- |
| 1 | `-tables <path>` | Launch flag with the highest priority |
| 2 | `server.tables_path` | Set in `configs/config.yaml` |
| 3 | `./tables.ofpd` | Default file in the current working directory when the first two are empty |

Relative paths resolve against the current directory of the launch command, so running the command from the server root is recommended

> [!NOTE]
> See the matching [Release](https://github.com/MarchSnow-1/OpenField/releases) notes for the required OFPD version<br>
> To build it yourself, see `ContainerFormat` in `protocoldata/protocoldata.go`

### 1.3 Prepare Configuration (Optional)

The server starts with built-in defaults and no configuration file. Copy the example configuration when you need to change ports, public addresses, the database, or the console language:

Windows (PowerShell):

```pwsh
Copy-Item .\configs\config.example.yaml .\configs\config.yaml
```

Linux / macOS:

```bash
cp configs/config.example.yaml configs/config.yaml
```

The console uses English (`en-US`) by default. For Simplified Chinese output, set `console.language` to `"zh-Hans"` or run `language zh-Hans` after startup; for Traditional Chinese output, use `"zh-Hant"` or run `language zh-Hant`; for Japanese output, use `"ja-JP"` or run `language ja-JP`. Every switch writes the change back to the configuration

## 2. First Launch

### 2.1 Launch Command

Windows (Release binary example; the actual file name depends on the downloaded release):

```pwsh
.\OpenField-vX.Y.Z-windows-amd64.exe -tables .\tables.ofpd
```

Linux / macOS:

```bash
./OpenField-vX.Y.Z-linux-amd64 -tables ./tables.ofpd
```

Running directly from source:

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

If `tables.ofpd` is already in the root of the current working directory, you can omit the `-tables` flag

### 2.2 Confirm Startup Succeeded

With the default en-US, the following four listener log lines indicate that the server is ready:

```text
[dispatch] HTTP server listening on 0.0.0.0:18881
[dispatch] HTTPS OAuth server listening on 0.0.0.0:443 (cert=./data/tls/server.crt)
[log-tcp] TCP server listening on [::]:21001
[game-tcp] TCP server listening on [::]:11001
```

### 2.3 What the Four Ports Do

| Port | Protocol | Purpose | Notes |
| --- | --- | --- | --- |
| 18881 | TCP / HTTP | Launcher version checks, server information, announcements, and the login endpoint | Required for client access |
| 443 | TCP / HTTPS | HTTPS login window and callback | Required for the login window; disabled when certificate loading fails without affecting other ports |
| 11001 | TCP | Main game connection | Required to enter the game after login |
| 21001 | TCP | Client log upload | Optional; leaving it closed usually does not affect gameplay |

> [!WARNING]
> On Linux / macOS, a regular user usually cannot bind port 443 directly. Run the server with sufficient privileges or grant the binary permission to bind low ports

To stop the server, type `quit` in the console or press `Ctrl+C` for a graceful shutdown

## 3. Create Your First Account

After the server starts and enters the interactive console, type:

```text
account create example@example.com ExamplePassword123
```

- `example@example.com`: the login email used by the client login window
- `ExamplePassword123`: the login password, 4 to 128 characters long. Do not include spaces, because the console splits arguments on whitespace and does not strip quotes

On success, the server returns the assigned UID:

```text
Created account email="example@example.com" (uid=1000001)
```

Common account commands at a glance:

| Command | Purpose |
| --- | --- |
| `account create <email> <password>` | Create an account and assign a UID |
| `account list` | List registered accounts and their online status |
| `account change <uid> <new_password>` | Change a password and disconnect the active session |
| `account del <uid>` | Delete an account and disconnect the active session |

With the default SQLite setup, accounts and saves are stored in `./data/openfield.db`; back it up regularly

> [!TIP]
> The login email is used only for authentication; the character nickname can be set separately after entering the game

## 4. Common Launch Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-config <path>` | `./configs/config.yaml` | Path to the configuration file |
| `-tables <path>` | None | Path to an external `tables.ofpd`, overriding the configuration value |
| `-debug` | Off | Log full inbound and outbound packets; turn it off after troubleshooting |
| `-h` | - | Show all launch flags |

## 5. Related Documentation

- [Client Access and Connectivity](client-connection_en-US.md): domain resolution, certificate installation, and connection ports
- [Configuration Guide](configuration_en-US.md): all configuration options plus single-player and multiplayer templates
- [Console Commands](console-commands_en-US.md): queries, item and character grants, teleporting, and routine maintenance
- [FAQ and Troubleshooting](faq-troubleshooting_en-US.md): startup failures, login errors, and connection timeout troubleshooting
