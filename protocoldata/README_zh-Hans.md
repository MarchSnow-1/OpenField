# protocoldata/ —— 仓库内置的协议数据快照

本目录存放 OpenField 服务端启动所需的协议数据，由 `ofextract` 从本地客户端解析后写入 `tables.gz`

## 这份数据是什么

`tables.gz` 是一个 OFPD 容器，包含服务端实际读取的静态表、协议描述符、配置表描述符、道具与场景的显示名，以及场景出生点索引

服务端运行期只读取这份预解析的数据，克隆仓库后无需再提取客户端即可直接启动

## 如何生成

在仓库根目录执行：

```bash
go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"
```

`-client` 指向本地客户端目录，`-protocoldata` 指向容器输出路径

想审阅容器内容而不写文件时使用只读模式：

```bash
go run ./cmd/ofextract -inspect "./protocoldata/tables.gz"
```

它把各段导出成缩进 JSON 打到 stdout，原始字节段输出体积与 sha256，JSON 行集段输出完整行数据。把两次生成结果的 inspect 输出分别保存后 diff，即可看出这次更新改了哪些表

## 容器格式

`tables.gz` 是 OFPD 容器，以下是格式约定

```
魔数         4 字节      固定为 "OFPD"
容器版本     uint16      当前为 1，读取端只接受自己支持的版本
来源版本     变长字符串   生成时的客户端资源版本，如 2026-11-25-17-28-12
段数量       uint16      后续段条目个数
──── 每个段 ────
段名         变长字符串   如 net_descriptors / cfg_descriptors / tables / texts / scene_assets
段类型       uint8       1 表示原始字节，2 表示 JSON 行集
未压缩长度   uint64      载荷解压后的字节数
压缩长度     uint64      载荷压缩后的字节数
载荷                      gzip 压缩后的字节
```

约定：

- 多字节整数一律小端序，变长字符串是 LEB128 无符号长度前缀加原始 UTF-8 字节
- `JSON 行集`载荷是「名字 → 行数组」的 JSON 对象，每行是「protobuf 字段名 → 值」的对象
- `tables` 段的键是 `表名.子表名`，例如 `Item.Item`、`Shop.Pool`，与 `LoadSheet(excel, sheet)` 的参数一一对应
- `texts` 段的键是子表名，当前为 `StringItemText` 与 `StringScene`
- `scene_assets` 段的键是 `SceneConfig` 与 `MiniGame`
- 读取端跳过不认识的段名与未知段类型，行内不认识的字段也会被忽略，因此新增文本段或新增字段不需要修改读取端

## 更新时机

- 客户端资源版本变化后重新运行 `ofextract` 生成新的容器
- 业务代码开始读取新的表或子表后，把表名加入 `protocoldata/build.go` 的 `protocolTables` 并重新生成，否则内置数据模式下 `LoadSheet` 会按缺失表静默降级
- 重新生成后先跑 `go test -count=1 ./protocoldata/`，确认容器能正常解析且各必需段齐全，再把 `tables.gz` 一起提交
- 不要手工编辑 `tables.gz`，需要修改内容时改生成逻辑并重新生成
