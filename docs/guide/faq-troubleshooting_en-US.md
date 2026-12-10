# FAQ and Troubleshooting

This article organizes frequent issues as "symptom → cause → resolution"
Change one thing at a time, restart after each change, and keep the latest logs

> [!TIP]
> First record the complete `[openfield]`, `[dispatch]`, or `[game-tcp]` log lines, then attach console output, client screenshots, and reproduction steps

## Container

### `tables.ofpd` Not Found

**Symptom**
Startup exits immediately and the log contains:

```text
[openfield] load protocol data (./tables.ofpd): protocoldata: read ./tables.ofpd: ...
```

**Cause**
OpenField does not bundle protocol data, so a missing container, wrong file name, or different working directory all cause startup to fail

**Resolution**
Generate a container from the local client with OFPD-Parser, then place it in the runtime directory:

```pwsh
.\ofpd-parser.exe -client "C:\path\to\OverField" -out .\tables.ofpd
```

You can also specify the path explicitly:

```bash
go run ./cmd/openfield -tables ./tables.ofpd
```

Or write it to `server.tables_path`
The read priority is `-tables` > `server.tables_path` > `./tables.ofpd` in the current directory
When using a Release, confirm the working directory is the extracted directory

### OFPD Container Version Incompatible

**Symptom**
Startup exits and the log reports `container version ... is incompatible` or `... is below this build target ...`

**Cause**
The current build requires a newer container format
A different major version is incompatible, and a lower version within the same major version is too old

**Resolution**
Check the OFPD version required by the current Release, download a matching OFPD-Parser to regenerate the container, replace it, and restart
Compare `target` and `format` in the log and do not mix versions

## Login and Certificates

### Login Page Returns `400 untrusted redirect url`

**Symptom**

```text
400 Bad Request
untrusted redirect url
```

**Cause**
Client login carries `successUrl` or `cancelUrl`
The server accepts only relative paths, local addresses, hosts in `tls_extra_hosts`, and external hosts explicitly listed in `oauth_callback_hosts`
The default configuration does not allow the official SDK callback domain

**Resolution**
Add the domain the client actually uses to the `dispatch` section of `configs/config.yaml` and restart:

```yaml
dispatch:
  tls_extra_hosts:
    - "sdkapi-of-global.inutan.com"
  oauth_callback_hosts:
    - "sdkapi-of-global.inutan.com"
```

`oauth_callback_hosts` allows external callbacks and attaches credentials
`tls_extra_hosts` adds hosts to the certificate SAN and they are also treated as trusted callback hosts
When using a reverse proxy or a replacement domain, enter the domain the client ultimately requests

> [!WARNING]
> Login callbacks may carry credentials; do not add third-party domains of unknown origin to the allowlist

### HTTPS Login Page Certificate Error or Connection Failure

**Symptom**
The browser reports an untrusted certificate or `NET::ERR_CERT_AUTHORITY_INVALID`
The HTTP endpoint on 18881 works, but only the login window fails to open

**Cause**
The first start generates a self-signed certificate at `dispatch.tls_cert_file` and `dispatch.tls_key_file`
If the client does not trust the certificate or the certificate SAN lacks the access domain, the WebView refuses the connection
The default certificate contains only `localhost`, `127.0.0.1`, and `::1`

**Resolution**
Confirm that `dispatch.tls_extra_hosts` contains the domain the client actually accesses
After changing it, delete `./data/tls/server.crt` and `./data/tls/server.key` and restart to reissue them
Install the new `server.crt` in the trusted root certificate store, then fully restart the client
On Windows choose "Local Computer" and place it in "Trusted Root Certification Authorities"
A browser can confirm the certificate subject, SAN, and validity period

### Port 443 Already in Use

**Symptom**
18881 is reachable, but the log reports:

```text
[dispatch] warning: HTTPS listener 0.0.0.0:443 failed: listen tcp 0.0.0.0:443: bind: ...
```

**Cause**
`dispatch.oauth_listen_addr` listens on `0.0.0.0:443` by default
When IIS, Nginx, another OpenField instance, or a VPN occupies 443, the HTTPS login listener fails to start
The HTTP service on 18881 is unaffected

**Resolution**
Find and stop the process using the port:

```pwsh
Get-NetTCPConnection -LocalPort 443 -State Listen
```

> [!NOTE]
> The Dispatch and SDK ports requested by clients are usually fixed; changing only the server port without forwarding still does not restore login

## Multiplayer and Entering the Game

### Can Log In but Cannot Connect to the Game

**Symptom**
Login succeeds but the client hangs entering a scene, or reports a failure connecting to the game server
The server may have no `[game-tcp]` connection log

**Cause**
Login uses 18881/443 and entering the game uses 11001 by default
The client uses `dispatch.public_gate_ip` and `public_gate_port`, which need not equal the listen address
Common causes are `public_gate_ip` still set to `127.0.0.1`, `gateway.listen_addr` listening only on loopback, the firewall not allowing 11001, or NAT not forwarding public 11001

**Resolution**
Change the advertised address and listen address:

```yaml
dispatch:
  public_gate_ip: "192.0.2.10"
  public_gate_port: 11001

gateway:
  listen_addr: "0.0.0.0:11001"
```

Allow inbound TCP 11001 and, on a cloud server, also check the security group
Confirm the log contains a listener notice starting with `[game-tcp]`, then test the port from another machine
When exposing through public NAT, forward public 11001 to internal 11001
Log port 21001 is an optional channel and usually does not block entering the game when unreachable

> [!TIP]
> If the login page works but entering the game hangs, check `public_gate_ip`, 11001, and the firewall first
> If the login page does not open, check 18881/443, the certificate, and the callback allowlist first

## Console and Gameplay

### How to Find Item, Character, and Scene IDs

Do not guess IDs; use `ls`:

```text
ls item
ls item currency
ls char
ls scene
```

Each page has 20 entries, and the page number follows the keyword:

```text
ls item 2
ls item weapon 2
ls char 3
```

A scene name can be used directly for teleport, but may match several worlds
For precise operations, first look up the numeric ID with `ls scene`
See the [Console Commands Guide](console-commands_en-US.md) for all arguments

### Client Does Not Show Granted Characters

**Symptom**
The console receipt reports success, but the player's current character list has no new character

**Cause**
`give ... char` only writes account character data and does not push a character list update
New characters are sent on the next login

**Resolution**
Have the player exit fully to the login screen and log in again, not just switch scenes or return to the main menu
If they are still missing, check that the granted UID is the current account and that "added" in the receipt is not empty
Owned characters keep their original level, stars, ascension, and skills

### Configuration Write-Back Fails When Switching Language

**Symptom**
```text
Language switched to zh-Hans, but saving to the config file failed: ...; this session keeps the new language
```

**Cause**
The console tries to write the new language back to the YAML given by the current `-config`
A read-only file, a directory without write permission, broken YAML, or an abnormal `console` node type all cause failure
The session still uses the new language, but a restart may restore the old value

**Resolution**
Fix file permissions or YAML syntax according to the warning and confirm the server can write to the configuration directory
Confirm you are editing the configuration file actually used by the startup command
You can also change `console.language` to `zh-Hans` manually and restart

### Memorial Server Sends All-Items Mail

**Symptom**
A player who is new or whose mailbox is initialized for the first time receives several "all-items supply" mails, each with a count of 10000

**Cause**
`gameplay.memorial_supply_mail` is enabled by default
When initializing a player's mailbox, the server generates the all-items supply according to this switch; when disabled, it generates only the normal welcome mail

**Resolution**
Set `gameplay.memorial_supply_mail` to `false` and restart
Players whose mailbox has not been initialized no longer receive the supply
Historical mail already written is not deleted automatically; back up and handle the affected player data if needed

> [!WARNING]
> All-items supply is suitable only for a test environment; keep it disabled on a public server

## Logs and Feedback

### How to See Full Packets

By default only key business packets are logged; heartbeats, movement sync, client log uploads, and high-frequency read-only requests are not output one by one
Start with `-debug`, or set `log.debug` to `true`:

```bash
go run ./cmd/openfield -debug -tables ./tables.ofpd
```

You can also run `debug on` temporarily in the console
Full packets significantly increase log size, so run `debug off` or remove the startup flag after troubleshooting
Logs are written to `logs/openfield.log` by default and roll and compress by size, backup count, and age
When `log.dir` is empty, only console output is kept

### How to Submit a Useful Issue

Include the OpenField version or Release tag, operating system and startup command, relevant configuration excerpts, complete error logs, client screenshots or recordings, and fixes already tried
Before submitting, mask login emails, passwords, tokens, and public IPs
Do not just write "cannot enter" or paste an entire production configuration

> [!TIP]
> Minimal reproduction steps beat long descriptions, for example "fresh database → create account → log in → select character → stuck at 30% loading", with logs and screenshots attached

## Related Documents

- [Getting Started](getting-started_en-US.md)
- [Console Commands Guide](console-commands_en-US.md)
- [Complete Configuration Guide](configuration_en-US.md)
- [Client Connection and Multiplayer](client-connection_en-US.md)
