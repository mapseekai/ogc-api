# Changelog

[English](CHANGELOG.md) · 简体中文

## 未发布

[v0.2.1 发行说明（尚未发布）](docs/release-v0.2.1.zh-CN.md)

- 媒体参数即使值为空也必须匹配。忽略 `Accept` 列表空项，保留 `q=0` 排除规则。
- `Prefer: respond-async=""` 与 `respond-async` 等价。偏好名称只匹配 ASCII 字符。OpenAPI 说明了可选的 `Preference-Applied` 响应头。
- JSON 存储保留显式 `"outputs":{}`。设置 `MaxDocumentBytes = math.MaxInt` 时，结果文档仍保留流的完整内容。
- 流失败测试会等待并发名额恢复，允许结束观察器先返回、引擎再释放名额。
- 撤销作业前检查 JSON 协商结果和请求上下文。仅将独立的 `respond-async` 识别为异步偏好，采纳后才回写响应头。
- `datetime` 和 WFS 时间戳拒绝会丢失纳秒以下精度的值，并校验小时、时区偏移及小数分隔符。
- `Service.Normalize` 在输出传输列表为空时默认使用 `value`。保存的输出选择失效时返回 500，客户端提交无效选择时仍返回 400。
- 作业列表的 `self` 链接保留游标和每页数量。集合、要素和作业的分页链接同时检查参数个数和编码后的字节数。
- net/http、Gin 和 Fiber 示例按顺序转发多行 `Accept` 和 `Prefer`。

## [v0.2.0](docs/release-v0.2.0.zh-CN.md) — 2026-12-19

- 新增只读 WFS 2.0.0 与 WCS 1.0.0。宿主提供授权目录，执行要素查询，读取并编码栅格。
- WMS 和 WMTS 可定制能力文档、请求校验及协议异常。宿主可以直接传入已解码的参数。
- 支持按授权范围解析集合、生成分组发现文档、整页校验 GeoJSON。CQL2 引号字段、严格时间、格式协商和问题详情均可按需配置。

## [v0.1.0](docs/release-v0.1.0.zh-CN.md) — 2026-12-19

- 发布首个正式版 Go 模块，运行时代码和公开 API 与 rc.2 一致。
- 增加 WMTS KVP 像素边界测试，分别核对两个方向越界时的异常码和参数名。
- 明确[发布标准](docs/release-policy.zh-CN.md)与[已知符合性问题](KNOWN_ISSUES.zh-CN.md)。Gin 和 Fiber 独立示例依赖更新为 rc.2，API 比较覆盖 17 个公开包。

## [v0.1.0-rc.2](docs/release-v0.1.0-rc.2.zh-CN.md) — 2026-12-19

- 过程分页链接保留显式指定的格式。配置的查询限制无法容纳生成的链接时返回 500。
- 随包附上 WMS 权利人名单、OGC 和 W3C 声明，按来源清单核对分发资源。
- 默认文档改为英文，保留对应的中文指南。
- 修复集合地图路径携带多余段时误调用数据集渲染器的问题。无效路径返回 404，合法地图路径使用不支持的方法返回 405。
- 统一 `/processes` 及等价编码路径的分页和条件读取。空分页参数返回 400。分页响应提供作用域隔离的 ETag，使用 `private, no-cache`。快照发布时构建排序索引，避免每页重复排序。小型静态目录保留既有的 ID 顺序。
- OpenAPI 为 GET 声明条件请求头、ETag 与无正文 304。读取操作以外的方法保持原有响应契约。
- 增加 `features.ErrFeatureTooLarge`，调用方可以使用 `errors.Is` 匹配单要素超限。增加 `providertest.CheckFeatures` 和三个可运行接入示例，见[公共包与兼容策略](docs/public-api.zh-CN.md)。
- 修复 `make tidy` 清除示例模块已发布版本校验和的问题。新增独立构建、外部调用和 `make apidiff` 导出声明检查。

## v0.1.0-rc.1 — 2026-11-02（技术预览候选）

- 仅核心模块的预发布范围；不是正式 v0.1.0、完整 OGC 符合性或认证发布。候选安装与最终源码检查状态见[发行说明](docs/release-v0.1.0-rc.1.zh-CN.md)，不以本条目推断标签或远端安装已成功。
- 核心最低 Go 1.24.0，源码工作区/Fiber/Gin 示例最低 Go 1.25.0。示例不是对外可 import 的稳定适配器 SDK。
- 包含 #1 条件响应契约：WMS/WMTS、共享瓦片/地图的条件与编码输入，明确 200/304 结果及显式启用的 204 策略；授权/资源版本复核先于交付，Vary 合并及流生命周期保持。API Maps 接受后端 NotModified，但不允许 204；条件丢弃时关闭失败/取消不能返回成功。
- 包含 #2 有限 Features 过滤请求能力：CQL2 Text/JSON 的类型化表达式、queryables、参数与能力校验；实际求值由 Reader 完成，未取得 Features Part 3 官方 ETS 通过或认证证据。
- 包含 #3 默认关闭的要素 offset 扩展和有界集合目录分页；不改变旧 Reader 方法。普通属性过滤的保留名 `offset` 配置需迁移，见下方历史条目与 `docs/pagination.md`。
- Features CRUD、WFS、WCS（#4/#5/#6）仍不在实现与本次发布范围，不通过本次候选隐式启用。
- 历史官方 CITE 失败、跳过和本地 ETS 修订分开披露；没有将历史通过计数冒充本候选复验。原正式发布门禁保留，不以技术预览替代其处理。

以下 Unreleased 条目保留开发期间的原始日期与说明，属于候选包含的开发历史，不是独立正式发行。

## Unreleased — 2026-10-31

- WMS/WMTS 与共享瓦片读取新增条件/编码输入、明确 Content/NotModified/NoContent 结果、默认关闭的空结果 204 profile 及交付前宿主复核；弱 ETag 处理复用，Vary 与宿主维度合并，旧 Reader/回调保持兼容。见 `docs/conditional-responses.md`。

- Features 新增默认关闭的 `OffsetPagination`，将无符号 offset 传给 Reader，显式 `NextOffset` 生成后续链接；与 cursor 互斥，保留 limit 截断及所有筛选/CRS 参数。
- 集合目录可选择有界 limit/offset 分页，支持按页/ID 惰性富元数据；授权与能力独立注册，页外授权路由可达，分页 ETag 按 Scope/路径/参数/表示隔离。旧静态目录与 Reader 方法保持不变。
- `offset` 成为普通属性过滤保留名；使用该名称的 `FilterProperties` 配置需迁移，CQL2 queryable 不受影响。详见 `docs/pagination.md`。

## Unreleased — 2026-10-14

- 补齐数据集地图及 collections 选择、根 extent/CRS 与集合 CRS 发现；地图链接支持格式协商，默认 CRS84 省略可选头。覆盖新增成对的 DomainSet/RangeType 元数据资源及 OpenAPI。组合示例渲染真实 Origin，提供 PNG/JPEG/TIFF、CORS 和 CIS JSON 单元数据；原版 Maps/Coverages 开发定义消除此前14个失败。

- 继续修复官方测试：WMTS 接受 Sections=all 别名；Processes raw 多输出遵循固定 multipart 封装，异常支持 JSON 内容协商及 Vary；补齐 JSON/纯文本 echo 和真实格式输入负例，Processes 官方原版50通过、0失败。WMTS 仍保留官方问题99的两个失败，发布门禁未通过。

- 修正 WMS 版本优先级、1.1.1 操作别名、查询图层异常和能力边界框；修正 WMTS KVP FORMAT、异常 locator、不可查询图层、能力节选择与 REST Accept 协商。
- 过程列表增加 limit/cursor 分页和相应 OpenAPI 参数；增加由宿主验证的 `Catalog.ConformsTo` 声明入口。Tiles operationId 使用集合数据类型和标准操作后缀。
- CITE 宿主补齐地理边界点、维度/矩阵范围、唯一 REST 地址与同步/异步 echo Jobs；官方原版剩余失败与开发套件范围单独保留，未按通过计数。

- 官方 Features CITE 复验修正 OpenAPI limit 策略与 bbox 长度描述；新增读取官方 Blue Lake/透明瓦片数据的专用 CITE 示例，并记录完整套件的失败、跳过和发布边界。

- Staticcheck 执行固定到工具构建所用的 Go 1.27.0，修复 Go 1.27.2 CI 的导出格式不兼容；测试与构建保留环境版本矩阵。

- 测试按源文件同目录同名归并，集中场景、回归、压力、模糊测试和基准；保留全部既有测试入口。
- 按全局规范整理声明顺序、辅助函数和三组导入；Go 风格检查新增测试配对、布局、Helper 标记和接收者一致性验证。

- 新增Common、Features、Tiles、Maps、Coverages和Processes的类型、已实现profile和外部能力接口。
- 新增框架无关的`api.Engine`、不可变发布快照、原子后端替换、预编码发现文档和OpenAPI生成。
- 新增Features逐要素流、标准limit截断、内容协商和有界执行文档解析。
- 新增共享瓦片/地图后端的WMTS/WMS桥接、公共错误映射和独立作业能力。
- 新旧引擎支持覆盖完整响应生命周期的并发准入；加固取消、HEAD/304、外部关闭异常和受保护的Finish回调。
- 新增组合运行示例、真实HTTP与2,000调用方并发测试，扩展fuzz、独立消费者和文档门禁。
- 新旧协议引擎的 MaxConcurrent 零值统一选择 1024 个完整响应的默认并发名额。


## 开发版本

### 协议能力

- WMS 1.0.0、1.1.0、1.1.1、1.3.0 的请求模型、目录校验、Capabilities 和异常编码。
- WMTS 1.0.0 KVP / REST 的 GetCapabilities、GetTile、GetFeatureInfo 与矩阵约束。
- 原始参数、坐标轴顺序、空样式项、字符串矩阵标识、图层 Limits、维度和可信公开地址处理。
- 字节与流内容、缓存元信息、可配置 HEAD，以及请求阶段观察事件。

### 接入与复用

- 标准 HTTP、Fiber v3 和 Gin 示例共用同一协议核心。
- Fiber 接入与测试位于 `examples/fiber3`，使用示例内 `ogcHandler`。
- 标准 HTTP 与 Gin 共享 `examples/internal/nethttp` 的发送实现和生命周期测试。
- 公共核心、框架示例与开发工具分别维护各自的配置。

### 可靠性与资源控制

- 错误 XML 使用继承父请求取消的独立 1 秒读取窗口。
- 引擎与接入层按 Payload / Plan 所有权执行关闭、Context 取消与异常清理。
- REST 资源宣告共用目录中的矩阵、图层 Limits、行列及像素规则。
- 目录与 REST 编译共用维度保留字校验。
- WMS 列表在展开前检查数量，REST 在完整候选路径命中后创建字段 Map。

### API 更新

`wmts.Router.Resources` 当前签名为 `Resources(layerID, catalog, baseURL, featureInfo)`，第二个参数采用完整 `wmts.Catalog`。初始调用中传入的 `Layer` 应调整为已验证 Catalog，以提供矩阵和 Limits 信息。

HTTP 接入代码统一位于示例目录。应用可以采用示例中的请求提取和响应写出方式，连接 `server.Engine` 与 `response.Plan`。

### 工程验证

- 开发工具由 Makefile 与 Python 脚本组织，Go 源码、Python 脚本和文档内 Go 示例沿用各自语言的格式工具。
- 文档文本采用 `.editorconfig` 约定，能力表由统一清单生成和校验。
- 公共 API GoDoc、goimports、Staticcheck 与 go vet 进入统一检查。
- 单元测试、真实 TCP 契约、race、四组 fuzz smoke 与内存分配基准。
- 14 份版本化 XML 夹具和固定官方 Schema/DTD 的本地校验。
- 三个 Go 模块构建、外部核心消费者与示例 internal 规则验证。
- 中文能力说明、快速开始、API 接入、架构与验证文档。


## 2026-10-14 — Review hardening

- Bound feature fields, discovery copies, process documents and result metadata before large encoding allocations; account for escaped strings and base64 expansion.
- Attempt all process output closes before propagating a Close panic; retain feature-page cleanup diagnostics.
- Enforce job identity after dismissal, wildcard conditional requests without ETag, shared routable IDs and strict execution option types.
- Align raw/binary/multipart/reference OpenAPI responses and mount every advertised WMTS REST binding in the combined example.
- Split snapshot publication into focused stages, share process result completion and avoid feature separator copies and redundant filter-policy cloning.
- Add shared resource API TCP contracts for net/http, Gin and Fiber; demonstrate host-level cross-protocol generation replacement and retirement.
- Breaking: both engines default to 1024 active responses; process Prepare requires a description budget; feature IDs and bounded JSON models reject custom encoders and malformed UTF-8.
- Add the Go 1.24.0 core CI job and bounded JSON fuzz regression.
