# protocoldata/ —— OFPD 容器格式与打包工具

[English](README_en-US.md) | [简体中文](README_zh-Hans.md) | [繁體中文](README_zh-Hant.md) | [日本語](README_ja-JP.md)

本目录定义 OFPD 容器格式、只读访问接口与中立打包器 `ofpack`，本仓库不附带任何数据文件

## 这个目录提供什么

| 内容 | 位置 |
| --- | --- |
| 容器格式与读写接口 | `protocoldata.go` |
| 容器内容导出 | `inspect.go` |
| 描述符注册 | `descriptors.go` |
| 行与消息互转 | `rowjson.go` |
| 中立打包器 | `cmd/ofpack` |

## 数据从哪里来

服务端启动需要一个 OFPD 容器，容器由使用者用自己持有的数据生成

本仓库不附带、不提供任何第三方游戏数据；你可以使用独立的 [OFPD-Parser](https://github.com/MarchSnow-1/OFPD-Parser)（见其 [Releases](https://github.com/MarchSnow-1/OFPD-Parser/releases) 页面）在本地生成容器，或使用本仓库的 `cmd/ofpack` 从通用输入组装容器

具体提取由使用者自行完成，相关权利归权利人所有

## 如何打包

`ofpack` 只接收通用输入：描述符字节、行集 JSON、可选的文本与场景行集

```bash
go run ./cmd/ofpack -descriptors ./net_descriptors.bin -rows ./rows -source-version example -out ./tables.ofpd
```

| 参数 | 说明 |
| --- | --- |
| `-descriptors` | 网络协议 FileDescriptorSet，必填 |
| `-cfg-descriptors` | 配置表 FileDescriptorSet，可选 |
| `-rows` | 行集目录，文件名去掉扩展名即段内表名 |
| `-texts` / `-scene-assets` | 文本与场景行集 JSON，可选 |
| `-source-version` | 数据来源版本，必填 |
| `-producer-version` | 生产者版本，缺省写 `unknown` |
| `-out` | 容器输出路径，必填 |

## 容器格式

```
魔数           4 字节      固定为 "OFPD"
格式版本       变长字符串   语义化版本，本构建写入 1.3.0
来源版本       变长字符串   数据来源版本
生产者版本     变长字符串   生成容器的工具版本
段数量         uint16      后续段条目个数
──── 每个段 ────
段名           变长字符串   如 net_descriptors / tables
段类型         uint8       1 表示原始字节，2 表示 JSON 行集
未压缩长度     uint64      载荷解压后的字节数
压缩长度       uint64      载荷压缩后的字节数
载荷                        gzip 压缩后的字节
```

约定：

- 多字节整数一律小端序，变长字符串是 LEB128 长度前缀加原始 UTF-8 字节
- `JSON 行集`载荷是「名字 → 行数组」的对象，每行是「字段名 → 值」的对象
- `tables` 段的键是 `表名.子表名`，例如 `Item.Item`
- 读取端跳过未知段名与未知段类型，行内未知字段同样忽略
- 读取端接受同主版本内不低于 1.3.0 的版本，主版本不同则拒绝

## 版本策略

服务端要求容器格式不低于本构建目标版本，低于它会被拒绝并提示重新生成

生产者版本只写入启动日志与导出结果，不参与拒绝判断；次版本升高表示新增能力，修订版本升高表示修正

## 使用注意

不要手工编辑容器，需要修改内容时重新打包

容器与中间产物都放在仓库外或 `.dev/`，不要提交
