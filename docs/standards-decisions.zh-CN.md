# 标准语义与实现来源

[English](standards-decisions.md) · 简体中文 · [文档目录](README.zh-CN.md)

本页记录 `ogc-api` 遵循的协议标准、避免协议歧义的关键线协议决策，以及设计时对照的上游参考项目。精确的版本矩阵见[协议支持说明](compatibility.zh-CN.md)。

## WMS 与 WMTS 标准入口

操作与异常规则遵循已发布的 [WMS](https://www.ogc.org/standards/wms/) 和 [WMTS](https://www.ogc.org/standards/wmts/) 规范。

| 协议 | OGC 文档标识 |
| --- | --- |
| WMS 1.0.0 | 00-028 |
| WMS 1.1.0 | 01-047r2 |
| WMS 1.1.1 | 01-068r3 |
| WMS 1.3.0 | 06-042 |
| WMTS 1.0.0 | 07-057r7 |

## 线协议参数、轴序与能力文档

- **参数与列表。** 参数名进行 ASCII 大小写折叠，图层、样式和矩阵标识保留原样。`kvp.Params` 保留原始 Query，供调用方读取单值、列表和完整参数集合。列表先按原始字面逗号切分，再做 URL 解码，因此 `LAYERS=a%2Cb,c` 会解析为 `a,b` 和 `c`。`ListLimit` 在分配元素前拒绝超限列表，样式列表保留空项位置。实现见 [kvp/params.go](../kvp/params.go) 与 [wms/request.go](../wms/request.go)。
- **坐标轴与边界框。** `WireBBox` 保留请求顺序，`Bounds` 保留解释后的 XY 范围，`Normalized` 标识归一化状态。WMS 1.3.0 的轴序由 CRS 决定（`EPSG:4326` 为纬度在前、经度在后，`CRS:84` 为经度在前、纬度在后）。更早版本沿用旧的 XY 顺序。其他二维轴定义通过 `Catalog.Axes` 扩展。
- **WMTS 矩阵。** `TileMatrix` 标识保留字符串。瓦片坐标按矩阵宽高和图层 `Limits` 校验，查询像素按瓦片宽高校验。请求校验与 REST 资源宣告复用 [wmts/catalog.go](../wmts/catalog.go) 中的同一组函数。
- **能力文档与版本。** WMS `GetCapabilities` 按数值版本协商，内容操作按显式版本解析。WMTS `GetCapabilities` 处理 `AcceptVersions` 和 `Sections`。WMS 1.1.1 输出 `Dimension` 与 `Extent`（含 `default` 和 `nearestValue`），WMS 1.3.0 使用对应的 `Dimension` 属性。公开的 REST URL 与请求匹配共用同一套模板。实现见 [wms/capabilities.go](../wms/capabilities.go)、[wmts/capabilities.go](../wmts/capabilities.go) 与 [wmts/rest.go](../wmts/rest.go)。

## 异常与响应

WMS 1.0.0 在 `EXCEPTIONS=WMS_XML` 时返回 `WMTException`。WMS 1.1.x 和 1.3.0 使用版本化 `ServiceExceptionReport`，WMTS 使用 OWS `ExceptionReport`。编码器根据协议、版本和绑定方式选择 XML 结构与 HTTP 状态码。

`owscore.Error` 分开保存面向客户端的消息和内部原因，`Plan.ProtocolError` 记录协议结果。后端返回 `response.Payload`，引擎构造 `response.Plan`，宿主调用一次 `Finish` 关闭资源并执行完成回调。错误文档使用独立的 1 秒读取窗口，同时继承父请求取消。实现见 [exception/encode.go](../exception/encode.go)、[response/plan.go](../response/plan.go) 与 [server/engine.go](../server/engine.go)。

## 资源式 API 决策

| 标准来源 | 决策 |
| --- | --- |
| [Common 1.0](https://docs.ogc.org/is/19-072/19-072.html) | 从授权快照生成链接与发现文档。Landing Page 类标识使用 `/conf/landing-page`，`conformance` 使用完整 OGC 关系 URI。 |
| [Features 1.0.1](https://docs.ogc.org/is/17-069r4/17-069r4.html) | 按 `/req/core/fc-limit-response-1` 截断超限正数 `limit` 而非报错。接受四或六个 `bbox` 坐标。组合服务中同时提供短 `conformance` 关系与 Common 的完整 URI。 |
| [Features Part 2](features-crs.zh-CN.md) | `bbox` 解释与输出 CRS 保持独立。 |
| [Features Part 3](features-filtering.zh-CN.md) | 将受限 CQL2 子集解析为类型化表达式，由后端评估谓词。 |
| [Tiles 1.0](https://docs.ogc.org/is/20-057/20-057.html) | 发布带显式限制的规则集合网格。 |
| [Maps 1.0](https://docs.ogc.org/is/20-058/20-058.html) | 只给定宽或高时，由渲染器负责保持像素纵横比。 |
| [Coverages 草案](https://docs.ogc.org/DRAFTS/19-087.html) | 将读取子集固定在 19-087 1.0.0rc4，不自动跟随可变草案。 |
| [Processes 1.0](https://docs.ogc.org/is/18-062r2/18-062r2.html) | 默认返回 raw 输出，通过 `Prefer` 协商异步执行。提交返回 201，未完成结果返回 `result-not-ready`。 |

文档结构参考 [Processes 官方 Schema](https://schemas.opengis.net/ogcapi/processes/part1/1.0/openapi/schemas/)，HTTP 缓存语义见[条件响应接入](conditional-responses.zh-CN.md)。越界瓦片与越界像素（`PointIJOutOfRange`）的区分见 [WMTS 套件差异说明](cite-results-2026-10-15.zh-CN.md)。

## 本地 XML 校验

运行 `make schema` 即可离线校验 XML 夹具。`scripts/validate_xml.py` 通过本地 XML Catalog 和 `xmllint --nonet`，依据 [schemas.lock.json](schemas.lock.json) 中固定的 Schema 和 DTD 校验文档。WMS 1.0.0 异常检查良构性，其余夹具按版本化 DTD 或 XSD 校验，共覆盖 14 份黄金 XML（普通能力文档、带维度能力文档与异常文档）。仅凭 XML 良构无法证明符合协议规范。

## 实现参考

| 项目 | 对照内容 |
| --- | --- |
| [MapProxy](https://github.com/mapproxy/mapproxy) | WMS 历史版本、请求规则、WMTS 路径与 XML 组织 |
| [go-tileproxy](https://github.com/flywave/go-tileproxy) | Go 请求模型以及 WMS 和 WMTS 操作处理 |
| [ogc-osgeo](https://github.com/flywave/ogc-osgeo) | OGC XML 与坐标标识模型 |
| [ogc-specifications](https://github.com/PDOK/ogc-specifications) | 协议结构与参数解析 |

资源式 API 借鉴了 pygeoapi 的协议实现分离和 GeoRust `ogcapi` 的类型与能力拆分，未复制其数据库驱动或内置调度器。上游提交与文件 SHA-256 摘要固定在 [references.lock.json](references.lock.json)。核心模块仅依赖 Go 标准库，并通过 `goimports`、Staticcheck、`go vet` 和 race 检查验证。
