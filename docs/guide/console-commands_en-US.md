# Console Commands Guide

OpenField opens an interactive console after startup
Accounts, grants, teleports, static table queries, and status checks are all handled here
Command names and subcommands are case-insensitive, while UIDs, IDs, emails, passwords, and keywords are parsed as written

> [!NOTE]
> The UIDs, item IDs, character IDs, and world IDs in examples are placeholders; query them first with `online`, `ls item`, `ls char`, and `ls scene`

## Entering the Console

Seeing the prompt means the console is ready:

```text
[console] Interactive console ready. Type 'help' to list available commands.
openfield> 
```

Enter `help` for an overview, `?` is an alias, and `help <command>` shows help for one command
If it is still in English after startup, run `language zh-Hans`, `language zh-Hant`, or `language ja-JP` to switch the language

In line-editing mode, press `Tab` to complete commands, subcommands, and arguments, and `↑` / `↓` to browse the last 128 history entries

## Command Reference

| Command | Aliases | Purpose | Minimal example |
| --- | --- | --- | --- |
| `help [command]` | `?` | Show an overview or help for one command | `help give` |
| `online` | `list` | Show online players, worlds, channels, and addresses | `online` |
| `give <uid\|all> item <item_id\|all> [count]` | none | Grant items or all items | `give 100001 item 101 10` |
| `give <uid\|all> <item_id\|all> [count]` | none | Legacy numeric item grant | `give 100001 101 10` |
| `give <uid> char <char_id> [char_id...]` | none | Add characters to one account | `give 100001 char 101001` |
| `ls <scene\|char\|item> [keyword] [page]` | none | Query static tables with pagination | `ls item currency` |
| `tp world <uid\|all> <world_id\|world_name>` | subcommand `w` | Switch world only | `tp world 100001 9999` |
| `tp channel <uid\|all> <channel_id>` | subcommand `ch` | Switch channel only | `tp channel 100001 2` |
| `tp <uid\|all> <world_id\|world_name> [channel_id]` | none | Teleport to a world and channel together | `tp 100001 9999 2` |
| `tp list [keyword]` | subcommands `worlds`, `scenes` | List teleportable worlds | `tp list` |
| `photo reset <uid\|all>` | `photoreset` | Reset the photo wall daily upload quota | `photo reset all` |
| `tps` | `status` | Show TPS, tick time, packet rates, and memory | `tps` |
| `debug [on\|off]` | none | Toggle full packet logging | `debug on` |
| `language [zh-Hans\|zh-Hant\|ja-JP\|en-US]` | `lang` | Show or switch the console language | `language zh-Hant` |
| `op <uid>` | none | Grant the built-in administrator node | `op 100001` |
| `deop <uid>` | none | Revoke the built-in administrator node | `deop 100001` |
| `perm [uid]` | `perms`, `permissions` | List the permission tree or direct grants for one account | `perm 100001` |
| `perm grant <uid> <node>` | none | Grant one permission node | `perm grant 100001 chat.mute` |
| `perm revoke <uid> <node>` | none | Revoke one permission node | `perm revoke 100001 chat.mute` |
| `mute <uid> [time]` | none | Mute a player, defaulting to 1h | `mute 100001 1h` |
| `unmute <uid>` | none | Lift a player's mute | `unmute 100001` |
| `quit` | `exit`, `stop` | Gracefully shut down the server | `quit` |

## Account Management

An account is the email and password used on the login page; the in-game nickname is changed in the client

### Creating an Account

```text
account create <email> <password>
```

Example: `account create owner@example.com StrongPass123`

- The email is 1–128 bytes and cannot duplicate an existing account
- The password is 4–128 characters
- A new account is assigned a numeric UID used by `online`, `give`, `tp`, and `account`
- `account add` is equivalent to `account create`

> [!WARNING]
> Do not put real production passwords or login tokens in screenshots or issues

### Viewing Accounts

```text
account list
```

`account ls` is an alias
The list shows UID, login email, whether a password is set, and whether the account is online

### Changing a Password

```text
account change <uid> <new_password>
```

Example: `account change 100001 NewStrongPass456`

Changing the password revokes old login tokens and kicks the online account
`account passwd` and `account pwd` are aliases

### Deleting an Account

```text
account del <uid>
```

Deleting an account also kicks its online session
`account delete` and `account rm` are aliases

> [!WARNING]
> The console has no recycle bin; confirm the UID and back up the database before deleting

## Querying Static Tables

`ls` queries scenes, characters, and items in one place, 20 entries per page, with names shown in the current console language

```text
ls <scene|char|item> [keyword] [page]
```

| Type | Accepted forms | Displayed fields |
| --- | --- | --- |
| Scene | `scene`, `scenes` | Scene ID, display name, internal scene name |
| Character | `char`, `chars`, `character`, `characters` | Character ID and name |
| Item | `item`, `items` | Item ID, name, and tag |

The old root commands `scenes`, `items`, `worlds`, and `find` were removed and report an unknown command
Use `ls scene`, `ls item`, and similar forms consistently

Paging rules:

- With no keyword or page, start from page 1
- A positive integer as the second argument is a page number and cannot be combined with a keyword
- A second argument that is not a positive integer is a keyword, and a positive third argument is the page
- An out-of-range page reports the current total number of pages

```text
ls scene
ls scene 9999
ls scene Lotta
ls item
ls item currency
ls item weapon
ls item gacha 2
ls char
ls char Fei
```

Scenes accept a numeric ID, the current-language name, or the internal scene name
Characters list only entries marked for display in the configuration
Item categories include `currency`, `weapon`, `armor`, `fashion`, `material`, `furniture`, `food`, `poster`, `pet`, `head`, `dyestuff`, and `expbook`

> [!TIP]
> Before searching names in a language, switch to that language; `ls` updates both the name column and the header

## Granting Items

```text
give <uid|all> item <item_id|all> [count]
```

- `uid` is the target player's numeric UID
- `all` means every online player
- `item_id` is the numeric item ID, which can be found with `ls item`
- `all` in the item position grants every item in the configuration table
- `count` is a positive integer and defaults to 1 when omitted

```text
openfield> give 100001 item 101 500
Granted item 101 x500 to uid=100001 (new total=500, online (pushed 1400 PackNotice))
```

If the player is offline but already has a character save, the receipt shows "offline (saved to db)"
The item is written to the database and remains after the next login

The actual number of item kinds depends on your OFPD container

The legacy numeric form remains supported:

```text
give <uid|all> <item_id|all> [count]
give 100001 101 2
```

It is equivalent to `give 100001 item 101 2`

> [!WARNING]
> `item all` writes every item in the configuration table, may noticeably increase database size, and affects the economy; on a public server, first confirm the impact on a test account

When granting one item, a linked character is unlocked at the same time
Online players receive an inventory update notification immediately
All-item grants follow the database result, and some equipment that depends on instance data is not included in the immediate push

## Granting Characters

```text
give <uid> char <char_id> [char_id...]
```

Character grants accept only a single account UID; `give all char` is not supported

```text
openfield> give 100001 char 101001 101002
Account 100001 character grant complete: added 101001 (Example Character A), 101002 (Example Character B); skipped none (new characters appear after relogin)
```

- Multiple character IDs can be listed at once, and duplicate IDs are removed first
- All IDs are written only after every ID validates; one unknown ID rejects the whole batch
- No character is written when the UID does not exist
- Owned characters are skipped and keep their level, stars, ascension, and skills
- The receipt adds the current-language name in parentheses when a name can be found
- New characters are not pushed immediately; the target player must log in again to see them

## Scene Teleport

Every teleport target must be online
`all` means every currently online player, and a single UID that is offline returns the failure reason

### Switching World Only

```text
tp world <uid|all> <scene_id|world_name>
tp world 100001 9999
```

`tp w` is shorthand
If the world ID does not exist, the console suggests checking valid worlds with `ls scene`

### Switching Channel Only

```text
tp channel <uid|all> <channel_id>
tp channel 100001 2
```

`tp ch` is shorthand; the channel must be a positive integer, and the current world is kept

### Switching Together

```text
tp <uid|all> <scene_id|world_name> [channel_id]
tp 100001 9999 2
```

Omitting the channel switches only the world and keeps the current channel
With `all`, every online player is handled one by one

### Listing Worlds

```text
tp list
tp list Lotta
tp worlds
tp scenes
```

`tp list` and `ls scene` use the same world data; prefer `ls scene` when paging through every world

> [!TIP]
> A short keyword may match several worlds; look up the numeric ID first when precision matters

## Resetting the Photo Wall Quota

```text
photo reset <uid|all>
photoreset <uid|all>
```

`photoreset 100001` is equivalent to `photo reset 100001`
`uid` must be a positive integer, and `all` resets today's upload quota for every player on the server

## Online and Status

### Online Players

```text
online
list
```

The output includes UID, nickname, world ID, channel ID, and connection address
It states clearly when no players are online

### Runtime Status

```text
tps
status
```

```text
Scene Sync TPS : 20.0 / 20  (avg=0.123ms max=0.456ms)
Packet Rate : total=12.5 pkt/s  1203_in=8.0/s  1206_out=8.0/s
Runtime : online=1  channels=1  goroutines=32  heap=18.50MB  uptime=1h2m3s
```

The three lines show scene sync TPS and tick time, total and 1203/1206 packet rates, and online players with process status

### Full Packet Logging

```text
debug
debug on
debug off
```

With no argument it toggles the state
`on`, `true`, `1`, and `enable` turn it on; `off`, `false`, `0`, and `disable` turn it off
When on, it outputs complete sent and received packets for heartbeats, movement sync, scene broadcasts, and the log server
The switch affects only the current process and is not written back to the configuration
To enable it at startup, use `-debug` or set `log.debug`

## Console Language

```text
language
language zh-Hans
language zh-Hant
language ja-JP
language en-US
lang zh-Hans
```

With no argument it shows the current language
A successful switch writes back to the configuration file given by `-config` for this startup:

```text
Language switched to zh-Hans and saved to the config file
```

`zh-Hans`, `zh-Hant`, `ja-JP`, and `en-US` are supported
An empty or unrecognized configuration value falls back to `en-US`, and the runtime switch takes priority over `console.language`
The switch applies to console output and later shutdown notices in the current session without a restart

If write-back fails, the new language stays for this session and a warning is shown:

```text
Language switched to zh-Hans, but saving to the config file failed: <reason>; this session keeps the new language
```

Common causes are a read-only file, a directory without write permission, or broken YAML
See [FAQ and Troubleshooting](faq-troubleshooting_en-US.md) for handling

## Permission Management

The permission tree uses the built-in `admin` node as its root, and the future chat console can attach child nodes
The server console itself needs no permission check; checks target in-game callers

### Granting an Administrator

```text
op <uid>
op 100001
```

Granting the same account again does not perform an extra write

### Revoking an Administrator

```text
deop <uid>
deop 100001
```

Revoking `admin` does not delete child nodes granted separately

### Viewing Permissions

```text
perm
perm 100001
perms 100001
permissions 100001
```

Without a uid, it lists nodes, parent nodes, and names
With a uid, it lists only nodes directly granted to that account
`perms` and `permissions` are aliases of `perm`

### Fine-Grained Grants

```text
perm grant 100001 chat.mute
perm revoke 100001 chat.mute
```

`node` is a node ID listed by `perm`
Granting and revoking only affect the specified node

### Mute and Unmute

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

`mute` defaults to 1h when time is omitted
Time accepts s, m, h, and d combinations in any order, and `forever` is permanent
Chat sent during a mute returns a failure status without writing history or broadcasting
A muted account stays muted after relogin and recovers automatically on expiry
`unmute` restores chat immediately

## Shutting Down the Server

```text
quit
exit
stop
```

All three request a graceful shutdown and release listen ports and database connections
Shut down with a command when possible so data being written can reach disk

## Related Documents

- [Getting Started](getting-started_en-US.md)
- [Complete Configuration Guide](configuration_en-US.md)
- [Client Connection and Multiplayer](client-connection_en-US.md)
- [FAQ and Troubleshooting](faq-troubleshooting_en-US.md)
