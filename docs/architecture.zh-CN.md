# 请求如何到达后端

[English](architecture.md) · 简体中文 · [文档目录](README.zh-CN.md)

`ogc-api` 将协议规则与数据存储、渲染和 HTTP 服务分开。宿主负责认证调用方、选择可信范围并管理连接。引擎为该范围加载一份不可变快照，校验请求，然后调用后端 Provider。宿主持有响应计划，直到调用 `Finish`。

## 请求流程

两个引擎共用同一套快照和响应生命周期，但没有把 REST JSON、WMS KVP 和 WMTS REST 强行合成同一种请求语义。分开处理可以避免参数规则含糊不清，同时让两侧复用 `response` 所有权和内部并发准入。

```text
宿主 HTTP 路由与认证中间件
  |
  +---> api.Engine（资源式 OGC API）
  |       |-- 去除部署前缀，按斜杠切分，每段解码一次
  |       |-- 从 AtomicCatalog 或 CatalogProvider 取一次快照
  |       |-- 动态目录先于预编码文档匹配
  |       |-- 交给 common、cql2、features、tiles、maps、coverages 或 processes 解析
  |       +-- 调用绑定在快照上的 Reader、Renderer 或处理服务
  |
  +---> server.Engine（WMS 与 WMTS）
          |-- 将原始 Query 或转义路径装入 server.Input
          |-- 从 CatalogProvider 或 server.Static 取一次快照
          |-- 使用 kvp、wms 或 wmts 按快照校验参数与资源
          +-- 调用 server.Handlers
  |
  v
response.Payload（字节切片、流、响应头、验证器）
  |
  v
response.Plan（状态码、响应头、Body、完成回调）
  |
  v
宿主写出响应 -> Plan.Finish -> 关闭内容、取消 Context、释放并发配额
```

## 两个入口

| 入口 | 引擎解析内容 | 后端边界 |
| --- | --- | --- |
| [api.Engine](../api/engine.go) | 资源路径、查询参数、表示形式与集合能力 | 绑定在快照上的 Reader、Renderer 或处理服务 |
| [server.Engine](../server/) | WMS 或 WMTS 版本、操作、图层、样式与矩阵 | 绑定在引擎上的 `server.Handlers` |

对于资源式请求，`api.Engine` 去除部署前缀后按斜杠切分，再对每段解码一次。转义的斜杠留在标识符内。动态目录优先于预编码文档。分派器在检查 HTTP 方法前先匹配完整路径。例如 `/collections/roads/map/extra` 直接返回 404，不会调用任何渲染器。对合法地图路径发起 `POST` 返回 405。

对于 WMS 和 WMTS，`kvp` 保留编码后的分隔符和空项位置。协议包负责解释不同版本的参数、轴序、网格限制和维度，并使用有界的 XML 辅助函数编码能力文档和异常。应用也可以绕过 `server.Engine`，直接调用 `wms.Parse`、`wmts.Parse` 或 `wmts.Router.Match`。线协议规则见[协议支持说明](compatibility.zh-CN.md)。

## 包职责与依赖

| 包 | 职责 | 主要项目内依赖 |
| --- | --- | --- |
| `owscore` | 协议标识、版本、错误、维度和部署限额 | Go 标准库 |
| `kvp` | 原始 Query 读取、列表切分与数值解析 | `owscore` |
| `wms` | WMS 请求、轴序、目录与能力文档 XML | `kvp`、`owscore`、`internal/xmlutil` |
| `wmts` | WMTS 请求、矩阵、REST 模板与能力文档 XML | `kvp`、`owscore`、`internal/xmlutil` |
| `response` | 字节与流内容、响应头、长度及关闭保护 | Go 标准库 |
| `exception` | 版本化异常文档与 HTTP 状态映射 | `owscore`、`response`、`internal/xmlutil` |
| `server` | 快照获取、请求编排、业务回调与观察事件 | 上述传统协议包 |
| `api` | 资源目录、能力分派与 OpenAPI 生成 | `common`、资源能力包、`response` |
| `adaptertest` | 宿主接入层共用的真实 TCP 契约测试 | 核心包与示例夹具 |
| `providertest` | 固定数据集上的 Features Reader 契约测试 | `common`、`features` |

`internal/xmlutil` 集中处理 XML 转义、元素配对和输出字节限额。各协议编码器保留各自的版本结构。HTTP 胶水代码位于 `examples/`。`examples/internal/nethttp` 供标准 HTTP 与 Gin 示例共用，Fiber 的 `ogcHandler` 位于 `examples/fiber3/handler.go`。

## 资源式协议引擎细节

`common` 定义共享模型、查询基础和安全错误。`features`、`tiles`、`maps`、`coverages` 和 `processes` 各自维护小而明确的能力接口与标准参数，不依赖数据库、渲染器或 Web 框架。

`cql2` 将受限的 CQL2 Text 或 JSON 子集解析为可长期保留的类型化表达式。它不执行筛选、不生成 SQL、不重投影。`features.Query.Filter` 与 `bbox`、`datetime` 和属性过滤按逻辑 AND 组合为后端查询，可查询字段来自集合显式声明的字段和类型。

`tiles.WMTS` 和 `maps.WMS` 是新旧协议之间的能力桥接。它们复用同一个 Reader 或 Renderer，保留已解析的矩阵、样式、维度与轴序信息，并转换公共错误类别。

Processes 的 `Validator`、`Executor`、`Submitter`、`JobReader`、`JobLister` 和 `Dismisser` 由宿主分别注入。执行和作业状态存储属于外部服务，协议层负责标准输入、输出选择和结果交付，不内置调度器。

## 目录快照与发布

[api.NewSnapshot](../api/catalog.go) 和 `server.NewSnapshot` 都会先校验元数据，再拷贝 Map 与 Slice，避免并发请求修改已发布状态。`api.NewSnapshot` 还会校验资源绑定、建立网格索引并预编码带验证器的发现文档。排序后的过程 ID 供 OpenAPI 生成和过程分页共用，分页请求只复制当页摘要。

每个请求只调用一次 `CatalogProvider`，并在同一份快照上完成路由、图层、样式、矩阵、维度和授权校验。默认情况下，`CollectionPaging` 只改变集合目录分页展示，惰性 `CollectionMetadataProvider` 按页或 ID 读取富元数据，路由仍来自快照。需要动态绑定时，可在请求内[按可见域解析集合能力](pagination.zh-CN.md#按需解析集合能力)。`api.AtomicCatalog` 会为新请求原子替换目录与后端绑定。[组合示例](../examples/ogcapi/)同时切换两个引擎，并在旧请求全部结束后关闭旧后端。

Reader、Renderer 和回调实现由请求共享，必须支持并发调用。解析出的类型化请求由单次调用独占。

## 响应所有权与生命周期

| 阶段 | 所有者 | 完成动作 |
| --- | --- | --- |
| 后端回调执行期间 | Provider | 读取内容并构造 `response.Payload` |
| 回调返回后 | 引擎 | 校验媒体类型与元信息，构造 `response.Plan` |
| `Engine.Handle` 返回计划后 | 宿主接入层 | 写出状态码、响应头与正文 |
| 发送完成、HEAD 或传输异常 | 宿主接入层 | 调用 `Plan.Finish` |

`response.Bytes` 以只读方式引用字节切片。`response.Stream` 封装 `io.ReadCloser` 并通过共享关闭保护释放资源。`response.Plan` 全程应以指针持有。

如果校验或内容协商在交付前失败，引擎会关闭已持有内容、取消 Context，并在清理后继续传播 panic。一旦 `Handle` 返回计划，宿主就负责完成收尾。`Plan.Finish` 关闭正文、汇总传输与关闭错误、取消 Context 并归还并发配额。重复调用 `Finish` 不会重复释放同一个配额。`Plan.BindLifetime` 通过受保护的内部回调确保宿主覆盖 `OnFinish` 或在其中 panic 时仍能完成取消与回收。

## 超时、并发与观察事件

`server` 的 `Config.Timeout` 覆盖目录读取、业务回调和正常正文读取，零值继承父请求取消。协议异常文档使用基于父请求派生出的独立 1 秒读取窗口。宿主负责连接写超时，外部 Reader 必须响应 Context 取消。

并发配额在请求进入时获取，在 `Plan.Finish` 归还，覆盖完整的流式发送周期。内部原子计数不为等待者建队列。不可变快照、预编码元数据和矩阵索引用于降低热路径分配。

在 `server` 中，`Observer` 同步接收事件。请求进入协议处理后（如成功的 GetTile），事件依次为 `start` → `business` → `handoff` → `finish`。已通过准入但在分派前就返回响应计划的请求（如 405），只触发 `start` → `handoff` → `finish`。并发配额已满时只触发 `reject`。

`ProtocolError` 记录协议结果，`Error` 记录处理或传输错误，`BytesRead` 统计服务端读取并交给传输的内容字节数。

更多内容见[接入 HTTP 服务](adapter-guide.zh-CN.md)、[条件响应接入](conditional-responses.zh-CN.md)、[并发配置与资源预算](high-concurrency.zh-CN.md)以及[公共包边界](public-api.zh-CN.md)。
