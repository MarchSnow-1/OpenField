# OpenField User Guide

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

This documentation set covers, in order, server deployment, configuration, client access, console maintenance, and common troubleshooting

For code structure, protocol tables, and test acceptance details, see the [development documentation index](../README_en-US.md)

## Documentation Map

| Document | When to Use It | What It Covers |
| --- | --- | --- |
| [Getting Started and Deployment](getting-started_en-US.md) | Running the server for the first time | Downloading a Release or starting from source, preparing `tables.ofpd`, confirming startup ports, creating your first account, and common launch flags |
| [Configuration Guide](configuration_en-US.md) | Adjusting server configuration | Every section of `configs/config.yaml` (network, database, gameplay, redemption codes, logging, language, update checks, permission bootstrap) plus single-player and multiplayer templates |
| [Client Access and Connectivity](client-connection_en-US.md) | Connecting a client to the server | Domain redirection, installing and reissuing self-signed HTTPS certificates, `tls_extra_hosts` / `oauth_callback_hosts`, and opening ports |
| [Console Commands](console-commands_en-US.md) | Day-to-day administration and item grants | Tab completion, language switching and persistence, account management, paginated `ls` queries, `give` item and character grants, `tp`, `online` / `tps` / `debug`, permission management with `op` / `deop` / `perm` / `perm grant` / `perm revoke`, and muting with `mute` / `unmute` |
| [FAQ and Troubleshooting](faq-troubleshooting_en-US.md) | Self-service when errors occur | Missing or incompatible containers, `400 untrusted redirect url`, certificates and port 443, character changes taking effect after relogin, logs, and feedback |

## Recommended Reading Order

1. First-time deployment: start with [Getting Started and Deployment](getting-started_en-US.md) and get startup and account creation working
2. Connecting a client: then read [Client Access and Connectivity](client-connection_en-US.md) to set up domain redirection and certificate trust
3. Customizing as needed: consult the [Configuration Guide](configuration_en-US.md) and [Console Commands](console-commands_en-US.md)
4. When problems arise: check [FAQ and Troubleshooting](faq-troubleshooting_en-US.md) first; if the issue persists, file an issue with the console log and a client screenshot
