# OpenField 文档总入口

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

本文档按读者分三部分：用户看使用文档，开发者看架构与设计文档，致谢单独成页

## 使用文档

入口是 [使用文档总览](guide/README_zh-Hans.md)，请按顺序阅读并按问题查阅对应分篇

| 文档 | 适合场景 | 内容概览 |
| --- | --- | --- |
| [快速上手与部署](guide/getting-started_zh-Hans.md) | 第一次搭服 | 下载与启动服务端、准备协议数据容器、创建首个账号 |
| [配置全指南](guide/configuration_zh-Hans.md) | 调整服务端配置 | 配置文件全区块说明与单人、联机模板 |
| [客户端接入与联机](guide/client-connection_zh-Hans.md) | 客户端连入服务端 | 域名重定向、证书信任与端口放行 |
| [控制台命令手册](guide/console-commands_zh-Hans.md) | 日常管理与发放物资 | 补全、语言切换、账号、发放、传送与权限命令 |
| [常见问题与排错](guide/faq-troubleshooting_zh-Hans.md) | 遇到报错自助排查 | 容器与版本、重定向、证书与常见启动问题 |

## 架构与设计文档

面向开发者与维护者，先读总览建立整体认识，再按任务深入对应分篇

| 文档 | 内容概览 |
| --- | --- |
| [系统总览](architecture/overview_zh-Hans.md) | 系统分层、启动链路、端口与数据流 |
| [并发与不变式](architecture/concurrency-and-invariants_zh-Hans.md) | 全局锁顺序、并发模型、幂等去重与纪念服差异 |
| [存储与配置](architecture/storage-and-config_zh-Hans.md) | 配置体系、`Store` 接口、SQL 表与 `player_kv` 约定 |
| [协议与 OFPD 容器](architecture/protocol-and-ofpd_zh-Hans.md) | TCP 帧与 Snappy、HTTP Dispatch 与 OAuth、OFPD 容器与静态表索引 |
| [游戏核心引擎](architecture/game-core_zh-Hans.md) | `Engine` 路由与兜底、登录握手、大厅初始化、场景同屏同步 |
| [游戏子系统](architecture/game-systems_zh-Hans.md) | 大世界与副本、角色装备、背包抽卡、任务活动、商业化、家园与多人等核心状态机 |
| [命令行入口与工具](architecture/cli-and-tools_zh-Hans.md) | 四个命令行入口、`pcapreader`、控制台国际化与树形权限 |

## 致谢

[致谢](acknowledgements_zh-Hans.md) 单独成页，感谢每一位帮助本项目进步的贡献者
