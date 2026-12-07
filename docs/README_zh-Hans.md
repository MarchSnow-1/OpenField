# OpenField 文档总入口

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md)

> 覆盖源码：全仓文档索引（覆盖 `cmd/`、`pkg/`、`protocoldata/`、`internal/`）
> 核对基线：`b1de720`
> 最后核对：2026-12-07

本目录是镜像代码结构的中文文档：21 篇分片文档 + 3 篇总览文档（架构、全局约定、协议索引），本文件是总入口

## 1. 阅读顺序建议

| 读者 / 场景 | 建议顺序 |
| --- | --- |
| 服主 / 普通用户 | [用户使用文档](guide/README_zh-Hans.md)（快速上手、配置、客户端接入、控制台命令、排错） |
| 新人第一次读 | `00-overview/architecture.md` → `internal/netx-and-dispatch/netx.md` → `internal/game/engine-and-login.md` → 按任务需要深入对应分片 |
| 改某个模块前 | 直接查 `docs/` 下对应分片，路径与代码目录一一对应（见第 2 节） |
| 排查协议问题 | `00-overview/protocol-index.md` |
| 编写或维护文档 | 本文第 3、4 节 → `.dev/docgen/template.md` → `.dev/docgen/glossary.md` → `00-overview/conventions-and-gotchas.md` |

## 2. 完整目录树

### 2.1 总览

| 路径 | 覆盖内容 |
| --- | --- |
| `00-overview/architecture.md` | 设计目标、分层边界、启动链路、端口与数据流、模块依赖矩阵及阅读索引 |
| `00-overview/conventions-and-gotchas.md` | 全局锁顺序、幂等去重、持久化、纪念服差异的约定汇总与跨文档口径约定 |
| `00-overview/protocol-index.md` | 全量 opcode 协议索引入口（由协议索引负责人维护） |
| `00-overview/acknowledgements.md` | 致谢 |

### 2.2 命令行入口与公共库

| 路径 | 覆盖内容 |
| --- | --- |
| `cmd/entrypoints.md` | `openfield` 的 19 步启动与退出链路、`ofdecode` 报文解码、`ofpack` 容器打包 |
| `pkg/pkg.md` | `pkg/` 的职责划分（当前为 `pcapreader`） |

### 2.3 配置、存储、传输与协议底座

| 路径 | 覆盖内容 |
| --- | --- |
| `internal/config-and-store/config.md` | `Config` 结构、默认值、YAML 加载与校验、4 个端口及关键配置项 |
| `internal/config-and-store/store.md` | `Store` 接口、SQLite/MySQL 方言、4 张 SQL 表与 `player_kv` 命名空间/key 约定 |
| `internal/permission/permission.md` | 权限树节点、父链继承判定、授予撤销与键值存档持久化、控制台命令 |
| `internal/netx-and-dispatch/netx.md` | TCP 帧格式、`PacketHead` 的 `flag` 位掩码、Snappy、序列号、会话与出站队列 |
| `internal/netx-and-dispatch/dispatch-and-http.md` | 31 条 HTTP Dispatch 路由、OAuth 回跳白名单、控制台与 `protocol.Registry` 编解码入口 |
| `internal/console/console_i18n.md` | 控制台文案查表、中英条目对齐、语言优先级与 `language` 命令 |

### 2.4 静态数据

| 路径 | 覆盖内容 |
| --- | --- |
| `internal/gamedata-and-protocoldata/protocoldata.md` | OFPD 容器格式、构建与解码链、段与行集读写、只读导出与验收 |
| `internal/gamedata-and-protocoldata/gamedata-core.md` | `Tables` 内存索引、`warm` 的 28 步加载顺序、缺表降级与取值器约定 |
| `internal/gamedata-and-protocoldata/gamedata-world-life.md` | 活动、生活职业、星云树节点奖励与场景出生点四块静态表索引 |

### 2.5 游戏业务

| 路径 | 覆盖内容 |
| --- | --- |
| `internal/game/engine-and-login.md` | `Engine` 路由总表、登录握手与顶号、登录推送序列、心跳离线与去重 |
| `internal/game/scene-and-sync.md` | `SceneManager` 频道内存态、1203→1206 同步、1208 TOD 与时间同步、场景快照补充 |
| `internal/game/world-interact.md` | 椅子/载具座位/篝火/月影点/天气等内存交互物、区域装置存档与 1016 种子化快照 |
| `internal/game/world-dungeon-explore.md` | 收集/宝箱/派遣与间隙探索、副本进入结算、祈愿树、挑战与深渊/BossRush |
| `internal/game/characters-and-equip.md` | 角色养成与编队、装备实例、映象、时装染色 1645–1656 与锁顺序 |
| `internal/game/inventory-shop-gacha.md` | 背包 `items_json` 与 1400 分片、商店限购、抽卡保底/历史/自选与 UP |
| `internal/game/progression-and-quest.md` | 任务、成就分组、手册旗标、补给箱、角色纪念章、签到与战令的进度及领奖账本 |
| `internal/game/activity-and-commerce.md` | 活动登录初始化、Generic 四通道、商业化状态流、邮件与体力/活力购买 |
| `internal/game/garden-life-pet.md` | 家园家具摆放与方案、生活技能与钓鱼、宠物/好友/名片与场景社交 |
| `internal/game/mp-and-photo.md` | MP 队伍/信标/房间状态机、局内结算与断线清理、摄影分享 2551–2564 |
| `internal/game/social-minigame-and-ability.md` | 乐器演奏、五子棋、`lock_seq.go` 锁表与去重器、委托、能力与能力徽章 |

## 3. 文档维护公约

| 编号 | 约定 |
| --- | --- |
| 1 | 改前必读：动某模块代码前，先读 `docs/` 下对应分片 |
| 2 | 改码同步改文档：凡新增或修改 opcode、字段、配置表依赖、状态机、锁顺序或 `MemorialMode` 行为，必须在同一次改动里同步更新对应文档 |
| 3 | 核实与纠错义务：读代码时发现文档与源码有出入，有义务顺手修正并在汇报里注明「已顺手纠错 docs/...」；不属本次可改范围的出入只上报，不越权修改 |

## 4. 文档编写规范

### 4.1 章节模板

分片文档固定 7 章，标题照抄、不增不删不换序：`1. 模块定位与职责边界`、`2. 核心数据结构与持久化`、`3. 协议与入口清单`、`4. 配置表依赖`、`5. 关键调用链与状态机`、`6. 并发、锁顺序与不变量`、`7. 关联测试与验收命令`

### 4.2 术语约定

标识符、状态码、枚举、字段名、配置表名、消息名、函数名、文件路径与 MsgID 按 `.dev/docgen/glossary.md` A 节原样保留；游戏概念按 B 节固定译法；该表的正式化口径见 `00-overview/conventions-and-gotchas.md` 第 5 节

### 4.3 引用格式

| 对象 | 写法 | 示例 |
| --- | --- | --- |
| 源码位置 | `文件名:行号`，区间用连字符，首次给仓库相对路径 | `internal/game/engine.go:366`、`engine.go:366-1049` |
| 配置表 | `命名空间.子表`，数据文件单独写 `.bytes`，源码裸名照抄 | `MoonStone.StoneUnlockData`、`Gacha.bytes` |
| opcode | 正文首次「数字 + 消息全名」，后续纯数字 | `1203 PlayerSceneSyncDataReq`、`1206` |
| 方向列 | 只写「客户端→服务端」或「服务端→客户端」 | 见 `00-overview/conventions-and-gotchas.md` 第 5 节 |

本目录三篇总览是索引与提炼，细节回查对应分片；表格引用的是分片文档自身的物理行号

## 5. 当前状态说明

| 项 | 状态 |
| --- | --- |
| 中文版 | 21 篇分片 + 3 篇总览已完成 |
| 英文版 | 待中文定稿后按模板逐段对应补 `*_en-US.md` |
| 头部三行元信息 | 「覆盖源码 / 核对基线 / 最后核对」的值留空，待 git 重置后按实际行数与新 commit 统一回填，参考 `.dev/docgen/header_original.md` |
| 正文行号 | git 重置后需重新对账，参考 `.dev/docgen/header_original.md` |
