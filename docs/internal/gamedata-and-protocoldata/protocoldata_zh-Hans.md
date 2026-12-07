# 协议数据容器

> 覆盖源码：`protocoldata/protocoldata.go`、`protocoldata/inspect.go`、`protocoldata/descriptors.go`、`protocoldata/rowjson.go`、`cmd/ofpack/main.go`
> 核对基线：`5f1717e`
> 最后核对：2026-12-07

## 1. 模块定位与职责边界

`protocoldata` 定义 OFPD 容器的格式、读写与导出，不包含任何数据文件

它只负责「已知字节怎么解析」与「已知段怎么序列化」，段里的内容由打包方决定

### 1.1 负责的范围

| 职责 | 实现位置 |
| --- | --- |
| 容器编码 | `protocoldata.go` 的 `Encode`、`EncodeWithProducer` |
| 容器解码 | `protocoldata.go` 的 `Decode`、`LoadFrom` |
| 本地容器查找 | `LoadFromEnv`，先看 `OPENFIELD_TABLES` 再看 `./protocoldata/tables.gz` |
| 段内容导出 | `inspect.go` 的 `Inspect` |
| 描述符编译 | `descriptors.go` 的 `DescriptorFiles` |
| 行与消息互转 | `rowjson.go` 的 `MessageToRow`、`RowToMessage` |

### 1.2 不负责的范围

| 不负责项 | 依据 |
| --- | --- |
| 从客户端资源包提取内容 | 本仓库不含提取代码 |
| 生成行集内容 | 行集由打包方提供，本包只做编码 |
| 决定容器落盘位置 | 写出由 `cmd/ofpack` 等调用方完成 |
| 校验业务字段含义 | 只按段类型解析，不解释字段语义 |

## 2. 容器格式

容器版本 2 的布局如下，多字节整数一律小端序

```
魔数           4 字节      固定为 "OFPD"
容器版本       uint16      当前写出版本为 2
来源版本       变长字符串   数据来源版本
生产者版本     变长字符串   v2 起存在
段数量         uint16      后续段条目个数
──── 每个段 ────
段名           变长字符串
段类型         uint8       1 原始字节，2 JSON 行集
未压缩长度     uint64
压缩长度       uint64
载荷                        gzip 压缩后的字节
```

变长字符串是 LEB128 长度前缀加原始 UTF-8 字节

## 3. 段类型与段名

| 段名 | 类型 | 内容 |
| --- | --- | --- |
| `net_descriptors` | 原始字节 | 网络协议 FileDescriptorSet |
| `cfg_descriptors` | 原始字节 | 配置表 FileDescriptorSet |
| `tables` | JSON 行集 | 按 `表名.子表名` 分组的行 |
| `texts` | JSON 行集 | 文本子表行 |
| `scene_assets` | JSON 行集 | 场景与小游戏行 |

读取端跳过未知段名与未知段类型，行内未知字段同样忽略

`texts` 段的键可带 BCP-47 语言前缀，例如 `zh-Hans.StringItemText`；无前缀键作为默认文本

## 4. 导出接口

| 接口 | 说明 |
| --- | --- |
| `LoadFrom(path)` | 读文件并解码，路径为空或读失败都返回错误 |
| `LoadFromEnv()` | 按开发约定查找容器，找不到返回错误 |
| `Decode(payload)` | 解析内存中的容器字节 |
| `Encode(source, sections)` | 写 v2 容器，生产者版本留空 |
| `EncodeWithProducer(source, producer, sections)` | 写 v2 容器并记录生产者版本 |
| `Inspect(path, out)` | 把容器导出成可读 JSON |
| `DescriptorFiles(raw)` | 把描述符字节编译成注册表 |
| `MessageToRow` / `RowToMessage` | 消息与行对象互转 |

### 4.1 数据访问

| 方法 | 说明 |
| --- | --- |
| `FormatVersion()` | 容器格式版本 |
| `ProducerVersion()` | 生产者版本，v1 容器返回空 |
| `SourceVersion()` | 数据来源版本 |
| `NetDescriptors()` / `CfgDescriptors()` | 两类描述符字节 |
| `TableRows(name)` | 按表名取行集 |
| `Texts()` / `SceneRows()` / `MiniGameRows()` | 文本与场景行集 |
| `Sections()` | 段描述列表，供导出工具使用 |

## 5. 版本策略

| 版本 | 含义 |
| --- | --- |
| `ContainerFormat` | 本构建写入并要求的目标版本，为 1.3.0 |
| `MinSupportedFormat` | 本构建接受的格式下限，同主版本内不低于它才兼容 |
| 语义化版本 | 主版本不同不兼容，次版本升高表示新增能力，修订版本升高表示修正 |

- 低于 `MinSupportedFormat` 的容器由服务端拒绝，报错写明本构建目标版本与指定资源版本
- 主版本不同的容器由读取端直接拒绝
- 同主版本内次版本或修订版本更高的容器按兼容处理，未知新增段与字段被跳过

## 6. 与相邻模块的关系

| 模块 | 关系 |
| --- | --- |
| `cmd/openfield` | 启动时调用 `LoadFrom`，校验格式版本，随后交给 `protocol` 与 `gamedata` |
| `cmd/ofpack` | 调用 `EncodeWithProducer` 写出容器 |
| `cmd/ofdecode` | 用容器或裸描述符构建协议注册表 |
| `internal/gamedata` | 从 `Data` 构建运行期索引 |

## 7. 不变量

- 段写入顺序与调用方传入顺序一致，同样的输入产生同样的字节
- 未知段不阻塞解析，但必需段缺失由调用方判断
- 解码失败不返回部分结果，避免调用方拿半份数据继续运行

## 8. 测试与验收

```powershell
$env:GOMEMLIMIT="2GiB"
go test -count=1 ./protocoldata/
go test -count=1 ./...   # 需要容器内容时先设置 OPENFIELD_TABLES
```

依赖真实容器内容的用例在没有容器时跳过，跳过信息会说明需要设置 `OPENFIELD_TABLES`
