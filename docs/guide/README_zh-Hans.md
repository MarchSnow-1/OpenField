# OpenField 使用文档

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

本文档目录按顺序覆盖搭服、配置、客户端接入、控制台维护与常见排错

如需查看代码结构、协议表与测试验收说明，请前往 [开发文档总索引](../README_zh-Hans.md)

## 文档导航

| 文档 | 适用场景 | 内容概览 |
| --- | --- | --- |
| [快速上手与部署](getting-started_zh-Hans.md) | 首次运行服务端 | 下载 Release 或源码启动、准备 `tables.ofpd`、确认启动端口、创建首个账号与常用启动参数 |
| [配置全指南](configuration_zh-Hans.md) | 调整服务端配置 | `configs/config.yaml` 全区块说明（网络、数据库、玩法、兑换码、日志、语言、更新检查、权限预置）与单人/联机模板 |
| [客户端接入与联机](client-connection_zh-Hans.md) | 客户端连入服务端 | 域名重定向、自签 HTTPS 证书安装与重签、`tls_extra_hosts` / `oauth_callback_hosts`、端口放行 |
| [控制台命令手册](console-commands_zh-Hans.md) | 日常管理与发放物资 | Tab 补全、语言切换与写盘、账号管理、`ls` 分页查询、`give` 发放道具与角色、`tp`、`online` / `tps` / `debug`、权限管理 `op` / `deop` / `perm` / `perm grant` / `perm revoke`、禁言 `mute` / `unmute` |
| [常见问题与排错](faq-troubleshooting_zh-Hans.md) | 遇到报错自助排查 | 容器缺失与版本不兼容、`400 untrusted redirect url`、证书与 443 端口、角色重登生效、日志与反馈 |

## 推荐阅读顺序

1. 第一次搭服：先看 [快速上手与部署](getting-started_zh-Hans.md)，跑通启动与建号
2. 连上客户端：再看 [客户端接入与联机](client-connection_zh-Hans.md)，完成域名重定向与证书信任
3. 按需自定义：查阅 [配置全指南](configuration_zh-Hans.md) 和 [控制台命令手册](console-commands_zh-Hans.md)
4. 遇到问题：先对照 [常见问题与排错](faq-troubleshooting_zh-Hans.md) 自检；仍未解决时附控制台日志与客户端截图提交 Issue
