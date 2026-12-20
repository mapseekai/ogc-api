# 协议支持说明

[English](compatibility.md) · 简体中文 · [文档目录](README.zh-CN.md)

下表列出已实现的操作。测试覆盖情况和部署限制见[已知问题](../KNOWN_ISSUES.zh-CN.md)。

本页与 [README](../README.zh-CN.md) 中的能力表由 [compatibility.zh-CN.json](compatibility.zh-CN.json) 维护，通过 `scripts/compatibility.py` 同步校验。独立测试覆盖见[符合性测试记录](cite-results-2026-10-15.zh-CN.md)。

<!-- compatibility:start -->

| 范围 | 版本 / 绑定 | 状态 |
| --- | --- | --- |
| WMS GetCapabilities / GetMap / GetFeatureInfo | 1.0.0、1.1.0、1.1.1、1.3.0 · GET KVP | 请求、目录、XML 与端到端测试 |
| WMTS GetCapabilities / GetTile / GetFeatureInfo | 1.0.0 · GET KVP / REST | 请求、目录、XML 与端到端测试 |
| WFS GetCapabilities / DescribeFeatureType / GetFeature | 2.0.0，只读 | GET KVP 和 POST XML、GML 3.2、GeoJSON、ResourceId 和标量比较 |
| WCS GetCapabilities / DescribeCoverage / GetCoverage | 1.0.0，GET KVP | 原生 CRS 下北向上网格的窗口查询，GeoTIFF 由宿主编码 |
| OGC API Common | 1.0 · JSON 资源发现 / OpenAPI 3.0.3 文档 | 资源、快照、缓存与 HTTP 回归 |
| OGC API Features | Part 1 / 1.0.1 · 只读 GeoJSON 查询 | bbox、datetime、limit 截断、属性过滤、游标及显式 offset 扩展、流式结果；集合目录可选分页 |
| OGC API Features CRS | Part 2 / 1.0.1 · 显式多坐标系 profile | 原生轴序/维度、独立bbox/输出CRS、Content-Crs；实际转换由Reader负责 |
| OGC API Features Filtering | Part 3 / 1.0 · 有限 CQL2 请求 profile | Text/JSON typed AST、queryables、能力与资源校验；执行由 Reader 负责 |
| OGC API Tiles | Part 1 / 1.0 · 集合瓦片读取 / 规则矩阵 | 矩阵、Limits、格式协商、WMTS 共享后端 |
| OGC API Maps | 1.0 · 数据集/集合地图读取 profile | 集合选择、发现元数据、尺寸预算、CRS 元信息、WMS 共享后端 |
| OGC API Coverages | 19-087 / 1.0.0rc4 · 草案读取 profile | 覆盖读取、轴子集、字段选择、domainset/rangetype 与 schema |
| OGC API Processes | Part 1 / 1.0 · 执行与外部作业 profile | 同步 / 异步、raw / document / multipart、作业结果 |
| net/http | examples/nethttp 示例 | 真实 TCP 契约测试 |
| Fiber | v3.5.0 · examples/fiber3 示例 | 真实 TCP 与延迟流测试 |
| Gin | v1.12.0 · 共享 HTTP 接入示例 | 真实 TCP 契约测试 |

<!-- compatibility:end -->

## WMS 请求

| 版本 | 地图参数 | 要素查询像素 | EPSG:4326 范围顺序 |
| --- | --- | --- | --- |
| 1.0.0 | `WMTVER`、`REQUEST=map`、旧格式名 | `X`、`Y` | 经度、纬度 |
| 1.1.0 与 1.1.1 | `SRS` | `X`、`Y` | 经度、纬度 |
| 1.3.0 | `CRS` | `I`、`J` | 纬度、经度 |

`GetCapabilities` 按数值版本进行协商。内容请求使用指定版本。同时提供 `VERSION` 和 `WMTVER` 时以 `VERSION` 为准。1.1.1 版也接受历史操作别名 `map` 和 `feature_info`。

WMS 1.3.0 的 `CRS:84` 采用经度在前。[解析器](../wms/request.go)将原始顺序保留在 `WireBBox`，将解释后的 XY 范围保存在 `Bounds`。使用 `Bounds` 前应先检查 `Normalized`。其他二维坐标系通过 `Catalog.Axes` 提供轴定义。`Layer.BoundingBoxes` 接收各投影 CRS 的 XY 边界框，库不做隐式重投影。编码器负责输出对应版本的轴序，根图层宣告公共坐标系和合并后的地理范围。

图层和样式列表先按原始字面逗号切分，再逐项解码。编码后的 `%2C` 属于标识符本身。样式列表保留空项位置。参数名进行 ASCII 大小写折叠，值保留原样。

## WMTS 请求

`GetCapabilities` 支持 `AcceptVersions`、`Sections`、`AcceptFormats` 和 `UpdateSequence`。服务端接受 `all` 作为 `All` 的兼容别名，其他节名按规范拼写校验。

矩阵标识为字符串。行列号按矩阵宽高与图层 Limits 校验，查询像素按瓦片宽高校验。KVP `GetFeatureInfo` 必须同时提供原瓦片的 `FORMAT` 和 `INFOFORMAT`。

[REST 模板](../wmts/rest.go)允许每个路径段包含一个占位符以及固定前后缀。固定格式在 `Fixed` 中声明，额外维度在 `Dimensions` 中声明。查询参数须与路径绑定值一致。宿主应将 `Accept` 传入 `server.Input.Accept`，以便 REST 请求正确返回 406 和 `Vary`。`Router.Resources` 使用同一套模板和完整目录匹配请求并生成资源地址，实现见 [wmts/catalog.go](../wmts/catalog.go)。

## 维度

维度名可使用 `Time`、`Elevation` 或业务名称，避开协议保留字。声明支持默认值、允许值和 `current`。WMTS 还接受 `default`，并为每个维度选择一个值，结果保存在 `TileRequest.Dimensions`。

WMS 通过 `Dimension.Validate` 回调支持时间区间、多值和近邻匹配。维度 XML 随版本变化，带维度服务可通过 `wms.Options.Versions` 选择 1.1.0、1.1.1 或 1.3.0。

## 参数和资源限额

`owscore.Limits` 中的零值字段采用 [owscore/types.go](../owscore/types.go) 定义的默认值。

| 配置项 | 默认值 |
| --- | ---: |
| `MaxQueryBytes` | 65,536 字节 |
| `MaxPathBytes` | 16,384 字节 |
| `MaxParameters` | 256 |
| `MaxLayers` | 64 |
| `MaxImageWidth` 与 `MaxImageHeight` | 各 8,192 像素 |
| `MaxImagePixels` | 16,777,216 |
| `MaxCapabilitiesBytes` | 8,388,608 字节 |

`LAYERS`、`STYLES` 和 `QUERY_LAYERS` 在分配列表元素前先检查数量。

## 异常与资源式 API

WMS 1.0.0 在 `EXCEPTIONS=WMS_XML` 时返回 `WMTException`，默认图像异常路径可能返回空正文。后续版本使用各自版本的 `ServiceExceptionReport`。WMTS 使用 OWS `ExceptionReport`，状态码随操作和绑定方式确定。

资源式 API 使用 JSON 问题响应，支持协商 `application/json` 或 `application/problem+json`（默认后者，并返回 `Vary: Accept`）。各标准的精确范围如下。

- Common 涵盖资源发现、JSON、缓存和 OpenAPI 文档生成。OpenAPI 生成与完整的 OAS 符合性分开记录。
- Features 涵盖 Part 1（1.0.1）只读查询，支持四或六维 bbox、时间交集、属性过滤和上限截断，游标为扩展。可按集合显式启用 Part 3 受限 CQL2 解析与 Part 2 多 CRS 元数据，实际过滤执行与坐标转换由 Reader 负责。
- Tiles 涵盖规则二维矩阵上的集合瓦片读取，支持字符串矩阵 ID、独立瓦片像素尺寸和矩阵 Limits。可变矩阵宽度和动态重分块不在范围内。
- Maps 在启用 `Catalog.Map` 时提供数据集与集合地图，支持有序 `collections` 选择、bbox 和缩放参数。默认 `CRS84` 地图省略可选 `Content-Crs`，其他 CRS 保留带尖括号 URI。发现链接通过 `Accept` 协商表示，旧 `f` 参数仍可使用。
- Coverages 涵盖 19-087 1.0.0rc4 草案读取子集、轴子集、字段选择、schema 以及成对发布的 CIS `DomainSet` 和 `RangeType` 资源。开发套件通过不等同正式认证。
- Processes 涵盖执行文档、同步与异步执行（异步须绑定外部 `JobReader`）、raw、document 与 multipart 输出、结果引用和基于游标的作业列表。回调、完整作业过滤类和自动抓取远程输入引用不在范围内。原始多输出请求按 Part 1 要求 29 返回 `multipart/related`，不随外层 `Accept` 改变。

路由与行为细节见[资源式 API 接入](ogc-api.zh-CN.md)、[多坐标系规则](features-crs.zh-CN.md)、[CQL2 子集](features-filtering.zh-CN.md)、[分页扩展](pagination.zh-CN.md)以及[条件响应接入](conditional-responses.zh-CN.md)。

## 只读 WFS 与 WCS

为每个授权目录创建独立入口。两个包都返回响应计划。发送完成或中断时调用计划的 `Finish` 方法。

| 入口 | 宿主职责 | 支持范围 |
| --- | --- | --- |
| [wfs.New](../wfs/engine.go) | 声明应用命名空间、集合和字段。Reader 按条件查询，返回当前页和匹配总数。 | GetFeature 每次查询一种要素类型。坐标采用 CRS84 或 CRS84h。hits 仅返回总数。 |
| [wcs.New](../wcs/service.go) | 发布原生网格和格式。Reader 按窗口读取、重采样并编码。 | 二维北向上网格。EPSG:4326 经度在前。尺寸参数使用 `WIDTH` 和 `HEIGHT`，或 `RESX` 和 `RESY`。 |

WFS 使用 `wfs.XMLName` 映射保留字段和非法 XML 名称，调用 `wfs.OriginalName` 可还原。Reader 使用原始字段名。跨页查询应保持要素 ID 稳定。WCS 接受与覆盖有正面积交集的窗口。覆盖之外的像元由宿主填入无数据值。

WFS 的 `Timestamp` 字段接受 RFC 3339 时间点，使用大写 `T`，时区用大写 `Z` 或数字偏移。小数秒第 9 位以后的数字必须全为零。比较条件中的时间无法精确表示时返回 400。Reader 提供的时间无法精确表示时，GML 和 GeoJSON 均返回 500。有效时间统一按 UTC 输出。

安装 `ogrinfo`、`gdal_create` 和 `gdalinfo` 后，运行 `OGC_TEST_GDAL=1 go test -count=1 ./wfs ./wcs`，可验证通过本地 HTTP 分页读取 WFS 以及 GeoTIFF 往返读写。

## WMS 和 WMTS 发布选项

两个协议包均提供 `EncodeCapabilitiesWithMetadata`。WMS 1.3.0 发布单图层时，启用 `NamedRootLayer` 可直接使用命名根图层。`OnlineResource` 指定服务地址，`OperationEndpoints` 指定各操作地址。WMTS 用 `WGS84Bounds` 设置图层范围。每个 `MatrixOrder` 必须恰好包含对应矩阵集的全部 ID，Limits 按同一顺序输出。

已解码的多值参数用 `kvp.FromValues`，已拆分且包含字面逗号的列表用 `kvp.FromDecoded`。宿主应在解码前限制原始输入大小。把结果交给 `ParseParamsWithPolicy`。原始查询串可直接使用 `ParseWithPolicy`。零值策略沿用原解析规则。`exception.EncodeWithPolicy` 可定制报告版本、公开字段、媒体类型和 HTTP 状态。

使用托管引擎时，可在 `server.NewWithOptions` 中设置解析规则、WMS 元数据和异常策略。WMTS 发布元数据由 `server.NewSnapshotWithWMTSMetadata` 设置。已解码的 `kvp.Params` 传给 `Engine.HandleParams`。

托管 WMS 开放 GetCapabilities 时也必须开放 GetMap。WMTS 可启用 `IgnoreEmptyAcceptLists` 忽略单个空 `ACCEPTVERSIONS` 或 `ACCEPTFORMATS`，重复参数仍会报错。

通过 `errors.Is(err, wms.BBoxCount)`、`wms.BBoxNumber`、`wms.BBoxNonFinite` 和 `wms.BBoxSpan` 分别识别坐标数量、数字格式、非有限值和非正跨度。图像尺寸错误可检查 `wms.SizeFormat`、`wms.SizeRange` 和 `wms.PixelLimit`。首个错误的协议码、locator 和 HTTP 状态保持不变。原因中不包含请求原值。

发布 WMTS 瓦片和要素信息地址时，`Template.Pattern` 只填路径。将可信的公开查询参数写入 `Template.FixedQuery`，例如 `style=day&rev=42`。省略开头的问号。值中的百分号和与号按 URL 规则转义。路由绑定这些参数，拒绝冲突值，写入 XML 属性时只转义一次。查询键不能同时充当路径变量。不要发布凭据。

## WCS 输入和服务异常

WCS GET 可通过 `Service.Handle` 传入原始查询串，也可通过 `Service.HandleDecoded` 按原顺序传入每次出现的 `kvp.DecodedParameter`。两条路径共用窗口计算和元数据逻辑。宿主在解码前限制原始查询大小。解码入口统计参数名、值和分隔符。对于 `COVERAGE=a%2Cb,c`，用 `Items: []string{"a,b", "c"}` 保留列表边界。仅凭解码后的字符串无法恢复这个区别。

在 `wcs.New` 前配置 `wcs.Config.ParsePolicy`。开启 `RequireUppercase` 可拒绝小写参数名。`RejectDuplicates` 拒绝所有重复键，`LastValue` 取最后一次出现的值。两种策略都将全部输入计入预算。选择重复值后才应用 `EmptyAsMissing`。`AllowedParameters` 按操作限制允许的键，需列出 SERVICE 和 REQUEST。开启 `ParametersBeforeVersion` 可先检查允许列表，再检查 VERSION。零值保留原行为。

引擎的 `Config.ExceptionPolicy` 和宿主提前失败时使用同一份 `exception.Policy`。宿主调用 `wfs.EncodeException` 或 `wcs.EncodeException`，传入错误和策略。回调接收公开字段，包括 Message。用 IncludeLocator 单独控制是否保留空属性。WFS 的 OWS 报告默认版本为 2.0.0，WCS 服务报告默认版本为 1.2.0。定制结果无效或报告超过 64 KiB 时，WFS 只返回错误，WCS 返回通用 500 响应。对每个返回的响应调用 `Finish`。
