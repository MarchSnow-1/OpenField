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
| `ping` | none | Check console liveness and return pong | `ping` |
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
| `perm` | `perms`, `permissions` | Show permission help filtered by the caller | `perm help` |
| `perm ls` | none | Show only the full permission tree | `perm ls` |
| `perm check [uid]` | none | Show your own or an authorized player's effective permissions | `perm check 100001` |
| `perm node add <uid> <node> [duration]` | none | Grant a node, optionally with an expiry | `perm node add 100001 admin.chat.mute 1d1h1m1s` |
| `perm node del\|remove <uid> <node>` | none | Revoke a node | `perm node del 100001 admin.chat.mute` |
| `perm group add <uid> <group> [duration]` | none | Add a player to a group, optionally with an expiry | `perm group add 100001 example 7d` |
| `perm group del\|remove <uid> <group>` | none | Remove a player from a group | `perm group del 100001 example` |
| `perm group list\|show\|create\|delete\|node` | none | View and manage group definitions and the overview | `perm group list` |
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

The permission tree has four roots, `admin`, `help`, `ping`, and `perm.check`, with 22 registered nodes
`admin` contains `admin.perm`, `admin.chat`, and the functional nodes; the full tree is shown below
The dynamic node `admin.perm.check.<uid>` is not registered; it exists implicitly per target UID and can be granted on its own

### Granting and Revoking an Administrator

```text
op <uid>
op 100001
deop <uid>
```

Granting the same account again performs no extra write, and revoking `admin` leaves separately granted child nodes in place
Both `op` and `deop` use the node `admin.op`

### Viewing the Tree, Groups, and Effective Permissions

```text
perm
perm help
help perm
perm ls
perm check
perm check 100001
perm group list
```

With no argument, `perm` prints multiline permission help identical to `perm help` and `help perm`; the local console shows every entry
In the chat console, `perm`, `perm help`, and `help perm` are filtered by the caller's permissions: the default group sees only `perm check` and `perm help`, and node and group lines appear only for callers holding their nodes
`perm ls` shows only the permission tree without the group overview; in the chat console it requires `admin.perm` and is denied without that node
`perm group list` shows the group overview; `perm check` shows the caller's own effective permissions, and checking another player with `perm check <uid>` needs `admin.perm.check.all` or the dynamic node `admin.perm.check.<uid>`
The local server console is fully privileged and is not limited to those two nodes when checking others; the markers `[Direct grant]`, `[Granted by group default]`, `[Inherited from a parent]`, and `[Path only]` mean a direct grant, a grant from a joined group, inheritance from a parent, and an ancestor path only

The multiline help printed by `perm`, `perm help`, and `help perm` (local console):
```text
Usage: perm <subcommand>
  perm ls                                  Show the full permission tree
  perm check [uid]                        Show your own or an authorized player's effective permissions
  perm node add <uid> <node> [duration]   Grant a node; duration accepts d/h/m/s and defaults to permanent
  perm node del|remove <uid> <node>       Revoke a player's node
  perm group add <uid> <group> [duration] Add a player to a group; duration defaults to permanent
  perm group del|remove <uid> <group>            Remove a player from a group
  perm group list|show|create|delete|node View and manage group definitions
  perm help                               Show this help
```

```text
Permission tree (22 nodes):
admin  Authorized administrator (Owns every node, including grants and revokes)
├── admin.perm  Permission management (Node and group edits plus full permission checks)
│   ├── admin.perm.node.add  Grant nodes (Grant a node to a player, optionally with an expiry)
│   ├── admin.perm.node.del  Revoke nodes (Revoke a granted node from a player)
│   ├── admin.perm.group.add  Add group members (Add a player to a group, optionally with an expiry)
│   ├── admin.perm.group.del  Remove group members (Remove a player from a group)
│   └── admin.perm.check.all  Check any permissions (Check any player's effective permissions)
├── admin.chat  Chat administration (Administration nodes of the chat console)
│   ├── admin.chat.mute  Chat mute (Mute a player from the chat console)
│   └── admin.chat.unmute  Chat unmute (Unmute a player from the chat console)
├── admin.give  Grant items and characters (Grant items or characters)
├── admin.tp  Teleport players (Teleport players to a world or channel)
├── admin.account  Manage accounts (Manage accounts and passwords)
├── admin.photo  Reset photo quota (Reset the photo wall daily upload quota)
├── admin.debug  Toggle packet debugging (Toggle full packet debug logging)
├── admin.op  Grant and revoke administrators (Grant or revoke an administrator)
├── admin.online  Query online players (Query online players)
├── admin.ls  Query static tables (Paginate static table queries)
└── admin.tps  Query runtime status (Query runtime status and packet rates)
help  Help (View available commands and usage)
ping  Ping (Check that the console is online)
perm.check  Check own permissions (Check your own effective permissions and groups)
```

The group overview printed by `perm group list`:
```text
Groups (1):
default  Default group (applies to everyone) (3 nodes)
    ├── help  Help (View available commands and usage)
    ├── ping  Ping (Check that the console is online)
    └── perm.check  Check own permissions (Check your own effective permissions and groups)
```

`perm check` first prints the direct-grants and groups sections before the effective-permission tree, each entry marked Permanent or with its remaining validity:
```text
Effective permissions of uid=100002 (3):
Direct grants (0):
Groups (1):
  default  Permanent
help  Help (View available commands and usage) [Granted by group default]
ping  Ping (Check that the console is online) [Granted by group default]
perm.check  Check own permissions (Check your own effective permissions and groups) [Granted by group default]
```

### Granting Nodes and Groups

```text
perm node add <uid> <node> [duration]
perm node del|remove <uid> <node>
perm group add <uid> <group> [duration]
perm group del|remove <uid> <group>
perm group list|show|create|delete|node add|del
```

The legacy node ID `chat` canonicalizes to `admin.chat` (chat administration, including mute and unmute), and `chat.mute` canonicalizes to `admin.chat.mute`; grant the specific `admin.*` nodes explicitly when more chat commands are needed, and write nodes with new IDs such as `admin.chat.mute`
`[duration]` accepts d/h/m/s combinations such as `1d1h1m1s`, with no months or years; omitting it or writing `forever` means no expiry
The expiry is persisted and takes effect automatically on expiry, with no manual revoke needed; the remaining validity in both `perm check` sections is computed at read time, prints non-zero d/h/m/s units only, and expired entries never appear

```text
Direct grants (1):
  admin.give  1h 30m remaining
Groups (2):
  default  Permanent
  moderators  2h remaining
```

Tab completion after `perm ` offers `ls`, `check`, `node`, `group`, and `help`; after `perm node ` it offers `add`, `del`, and `remove`; `perm node add <uid> ` offers node IDs, the positions after `perm group add|del|remove|show|create|delete` offer group IDs, and `perm group node add|del` offers group IDs first and then node IDs
Checks walk the parent chain, so granting a parent covers all its children; only the granted parent is stored and children are not expanded
For example, `admin` covers every `admin.*`, and `admin.perm` covers node and group edits plus full checks

### The Built-In Default Group

The built-in `default` group applies to every player automatically and contains `help`, `ping`, and `perm.check`
Unprivileged players can therefore run `help`, `ping`, and `perm check` in the in-game chat console, plus `perm` help showing only `perm check` and `perm help`
`default` cannot be deleted and needs no manual join or leave

### Mute and Unmute

```text
mute 100001
mute 100001 10m
mute 100001 2d12h30m
mute 100001 forever
unmute 100001
```

`mute` defaults to 1h when time is omitted
Time accepts s, m, h, and d combinations in any order, and `forever` means no expiry
Chat sent during a mute returns a failure status without writing history or broadcasting
A muted account stays muted after relogin and recovers automatically on expiry
`unmute` restores chat immediately

## In-Game Chat Console

The friend list shows a built-in friend named "Console" that always reports as online, and the built-in default group lets every player use the public commands

Sending a private message to that friend runs it as a console command, and the output returns as segmented private messages from the same friend

```text
help
ping
perm check
online
give 100001 101
```

| Command | Required node |
| --- | --- |
| `help` | `help` |
| `ping` | `ping` |
| `perm check` (self) | `perm.check` |
| `perm check <uid>` (other player) | `admin.perm.check.all` or dynamic node `admin.perm.check.<uid>` |
| `perm`, `perm help`, `help perm` | Filtered by each entry's node; the default group sees only `perm check` and `perm help` |
| `perm ls` | `admin.perm` |
| `online` | `admin.online` |
| `ls` | `admin.ls` |
| `tps` | `admin.tps` |
| `mute` | `admin.chat.mute` |
| `unmute` | `admin.chat.unmute` |
| `give` | `admin.give` |
| `tp` | `admin.tp` |
| `account` | `admin.account` |
| `photo` | `admin.photo` |
| `debug` | `admin.debug` |
| `op`, `deop` | `admin.op` |

`quit`, `exit`, `stop`, `language`, and `lang` are unavailable in game
Chat-console `help` and `help <command>` show only commands the caller may run, while local server-console `help` shows the full unfiltered list; in chat, `perm`, `perm help`, and `help perm` are likewise filtered by the caller's permissions
Typing `ping` returns `pong (console online)`, a quick liveness check for the console
The friend cannot be deleted or blocked; such requests fail with an explanation. One command replies with at most 8 segments of 200 runes each, and the remainder is truncated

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
