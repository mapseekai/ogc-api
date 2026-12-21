# 变更日志

[English](CHANGELOG.md) · 简体中文

## [v0.2.6](docs/release-v0.2.6.zh-CN.md)，2026 年 12 月 21 日

- WFS 原始 GeoJSON 字段可接受多种 JSON 类型。集合可以逐个批准静态声明之外的属性。
- WFS 可限制分页链接的偏移量，从请求位置计算上一页，并按扩展名允许非空的纯空白过滤值。
- FES 和 CQL2 Text 可按原文转发数字，不展开指数。

## [v0.2.5](docs/release-v0.2.5.zh-CN.md)，2026 年 12 月 21 日

- 逐个声明允许换行的扩展过滤参数。宿主可在拒绝多条 XML Query 前先查看类型名并授权。
- 允许 CRS84 查询窗口跨日期变更线。前后页链接均保留原窗口，Reader 负责解释西界大于东界的范围。
- 为 WFS 精确过滤与 CQL2 标量分别配置数字字节数和指数绝对值上限。请求和表达式的总大小限制仍生效。
- 通过原始 GeoJSON 属性白名单逐项允许对象、嵌套数组或精确标量。嵌套成员随整个属性公开。

## [v0.2.4](docs/release-v0.2.4.zh-CN.md)，2026 年 12 月 21 日

- 可先读取 WFS 路由信息，授权后再校验选择器。允许宿主显式声明扩展过滤参数。
- 可为编码后的要素 ID 指定公开集合标识，在分页链接中传递与本次请求等价的过滤条件。
- 分别声明过滤类型与输出类型。可保留精确数字的写法，在 CQL2 Text 中为嵌套逻辑表达式加括号。
- 原始 GeoJSON 可以单独声明属性和数组元素类型，按需接受空 Point。

## [v0.2.3](docs/release-v0.2.3.zh-CN.md)，2026 年 12 月 21 日

- WFS 可在选择授权目录前解析请求，支持已解码的 KVP 输入及复用已解析的 GET 和 POST 请求。
- 可启用 FES 精确十进制比较，也可让 CQL2 Text 始终对字段名加双引号。
- WFS 支持配置 XML 名称、要素和几何 ID、等价 CRS 标签、输出格式和分页地址。可独立映射 GeoJSON ID，直接校验原始要素，无需重复提供几何和属性。
- WCS 可在加载目录前预校验请求，使用 `errors.Is` 区分网格和范围错误。
- 可独立编码入口页和一致性文档，无需生成 OpenAPI。
- 可创建 WMTS 的 Web Mercator 网格及按数字层级排列的矩阵顺序。

## [v0.2.2](docs/release-v0.2.2.zh-CN.md)，2026 年 12 月 20 日

- 直接编码已授权的集合、分页目录和 OpenAPI 操作。资源式 API 和 WCS 可接收已解码的查询参数。
- CQL2 可按需解析字段类型、区分错误类别、定位字面量并将表达式编码为 Text。算术、ILIKE 和函数签名等扩展需要显式启用。
- WFS 可映射 XML 过滤引用并保留经过校验的 GeoJSON 要素。WFS 和 WCS 提供独立的异常编码入口。
- WMS 保留参数校验失败的具体原因。WMTS 可在 ResourceURL 中发布固定查询参数。

## [v0.2.1](docs/release-v0.2.1.zh-CN.md)，2026 年 12 月 20 日

- 媒体参数即使值为空也必须匹配。忽略 `Accept` 列表空项，同时保留 `q=0` 排除规则。
- 将 `Prefer: respond-async=""` 视同 `respond-async`。偏好名称仅匹配 ASCII 字符。在 OpenAPI 中说明可选的 `Preference-Applied` 响应头。
- JSON 存储保留显式 `"outputs":{}`。在 `MaxDocumentBytes = math.MaxInt` 时保留流式输出数据的完整性。
- 结束观察器仍在运行时，流失败测试会等待并发名额恢复。
- 撤销作业前先检查 JSON 协商结果和请求取消状态。仅将独立的 `respond-async` 视为异步偏好，并在实际采纳后回写响应头。
- 拒绝会丢失纳秒以下精度的 `datetime` 值和 WFS 时间戳。拒绝格式错误的小时、时区偏移和小数分隔符。
- `Service.Normalize` 在输出传输列表为空时默认使用 `value`。保存的输出选择无效时返回 500，客户端提交的输出选择无效时仍返回 400。
- 作业列表的 `self` 链接保留游标和条数限制。检查集合、要素和作业分页链接的参数数量和编码后大小。
- net/http、Gin 和 Fiber 示例按顺序转发重复的 `Accept` 和 `Prefer` 请求头。

## [v0.2.0](docs/release-v0.2.0.zh-CN.md)，2026 年 12 月 19 日

- 新增只读 WFS 2.0.0 和 WCS 1.0.0 包。宿主提供授权目录，执行矢量查询，并读取和编码栅格数据。
- 允许 WMS 和 WMTS 宿主自定义发现文档、请求校验和协议错误。支持直接传入已解码的参数，无需重建查询字符串。
- 新增按作用域解析集合、分组发现、有界 GeoJSON 分页，以及可选的 CQL2 引号名称、时间解析、内容协商和 JSON 问题详情规则。

## [v0.1.0](docs/release-v0.1.0.zh-CN.md)，2026 年 12 月 19 日

- 发布首个非预发布版 Go 模块。运行时代码和公开 API 与 rc.2 一致。
- 增加 WMTS KVP 像素边界测试，覆盖每个坐标轴越界时的异常码和定位参数。
- 补充[发布标准](docs/release-policy.zh-CN.md)与[已知符合性问题](KNOWN_ISSUES.zh-CN.md)。Gin 和 Fiber 示例改用 rc.2 作为独立依赖，API 对比覆盖 17 个包。

## [v0.1.0-rc.2](docs/release-v0.1.0-rc.2.zh-CN.md)，2026 年 12 月 19 日

- 在过程分页链接中保留显式格式参数。如果配置的查询限制无法容纳生成的链接，则返回 500。
- 附带 WMS 版权名单以及 OGC 和 W3C 声明。按来源清单核对分发的 schema 文件。
- 在调用渲染器之前，对多余的地图路径段返回 404。合法路由对不支持的方法仍返回 405。
- 对 `/processes` 及其编码别名应用相同的分页和验证器。空分页参数返回 400。分页响应使用 `private, no-cache` 和按作用域隔离的 ETag。快照只排序一次过程 ID。
- 在 OpenAPI 中为 GET 操作描述 `If-None-Match`、ETag 和无正文的 304 响应。
- 新增供 `errors.Is` 检查的 `features.ErrFeatureTooLarge`、[Reader 契约测试](providertest/)以及引擎配置和响应完成的可运行示例。
- 在 `make tidy` 期间保留已发布版本的校验和。新增独立示例构建、外部消费者请求测试和 `make apidiff`。
- 将英文设为默认文档语言，并在英文指南旁保留[中文文档](README.zh-CN.md)。

## v0.1.0-rc.1，2026 年 11 月 2 日

这份[技术预览](docs/release-v0.1.0-rc.1.zh-CN.md)按 MIT 许可证发布 Go 核心模块。消费者最低要求 Go 1.24.0，工作区和框架示例要求 Go 1.25.0 或更高版本。该版本不包含要素写入、WFS 和 WCS。

### 预览包含的 10 月 31 日变更

- 向 WMS、WMTS 和共享提供方转发条件与编码请求头。支持显式 304 结果和可选 204 响应。交付读取结果前检查权限，并合并 `Vary` 值。
- 新增类型化 CQL2 Text 和 JSON 解析、queryables 发现以及逐集合过滤限制。表达式由 Reader 求值。
- 新增默认关闭的要素 offset 扩展和采用惰性描述的有界集合分页。原有的 `offset` 普通属性过滤名需重命名，CQL2 queryable 名称不受影响。

### 预览包含的 10 月 14 日变更

- 新增数据集地图、有序集合选择、发现范围和可协商链接。默认 CRS84 地图可省略 `Content-Crs`。成对发布覆盖数据的域集和值域类型元数据。
- 新增资源发现、OpenAPI、GeoJSON 流、规则瓦片、地图和覆盖数据读取，以及同步和异步过程。通过桥接复用 WMS 和 WMTS 后端。
- 在发布和分发阶段统一校验标识符。将要素 ID 限制为字符串和数值。向 `processes.Service.Prepare` 传入正数描述预算。
- 校验显式过程选项，描述标量和 multipart 结果，并在撤销时保留作业标识。即使某个 closer 发生 panic，仍会关闭其余输出。
- 对没有标签的既有表示应用通配符条件。在分配输出缓冲之前检查编码长度。在 `Finish` 之前限制并发响应数，并排空被替换的提供方。

测量数据和未解决的断言见 [10 月复核报告](docs/fix-review-20261014.zh-CN.md)与[套件结果](docs/cite-results-2026-10-15.zh-CN.md)。

### 早期开发

最初的服务支持通过 KVP 和 REST 提供 WMS 1.0.0 至 1.3.0 和 WMTS 1.0.0。它引入了目录快照、有界 XML 生成和共享响应生命周期。适配代码已移至示例目录。

迁移旧调用方时，请将已验证的 `wmts.Catalog` 作为 `Router.Resources(layerID, catalog, baseURL, featureInfo)` 的第二个参数传入。路由器需要完整的网格和图层限制信息。参见[最初的回归记录](docs/go-review-fixes.zh-CN.md)。
