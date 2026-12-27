# 发布 OGC API 服务

[English](ogc-api.md) · 简体中文 · [文档目录](README.zh-CN.md)

使用 `api.Engine` 将自有数据后端发布为 OGC API Features、Tiles、Maps、Coverages 和 Processes 服务。你需要准备可信的公开 `BaseURL`（可包含部署前缀），并为每个要发布的资源实现对应的提供者接口。

`api.Engine` 与 `server.Engine` 并存，共用 `response.Payload`、`response.Plan` 以及相同的显式关闭契约。

## 发布要素集合

将你的 `features.Reader` 传入以下构造函数。它会发布 `roads` 集合，开启 `name` 属性过滤，并将默认分页大小设为 100。

```go
package application

import (
	"time"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func NewFeatureAPI(publicURL string, reader features.Reader) (*api.Engine, error) {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Spatial data service",
		BaseURL: publicURL,
		Collections: []api.Collection{{
			Metadata: common.Collection{ID: "roads", Title: "Roads"},
			Features: &features.Service{
				Reader: reader,
				Options: features.Options{
					DefaultLimit:     100,
					MaxLimit:         1000,
					FilterProperties: []string{"name"},
				},
			},
		}},
	})
	if err != nil {
		return nil, err
	}
	return api.New(api.Config{
		Catalog:       api.Static(snapshot),
		MaxConcurrent: 2048,
		Timeout:       10 * time.Second,
	})
}
```

将 `BaseURL` 设为受信任的外部绝对地址，不要包含查询串、用户凭据或 fragment。若首页位于 `/ogc/`，请使用 `https://example.org/ogc`。接下来[接入 HTTP 服务](adapter-guide.zh-CN.md)，将原始 `EscapedPath`、`RawQuery`、标准请求头和请求体交给 `Handle`，并请求 `/ogc/collections/roads/items?name=Main&limit=1` 验证接口。

在分页前先执行授权、`bbox`、`datetime` 和已声明属性条件。你的 `features.Reader` 需要处理 CRS84 反经线跨越，以及空几何和缺失时间字段的标准筛选语义。引擎按以下规则处理查询参数。

- `limit` 默认为 10，默认上限为 1000，可按集合配置。正整数超过上限（包括超出 `uint64` 的十进制值）时截断为上限。零、负数和非整数返回 400。该规则依据 Features 1.0.1 `/req/core/fc-limit-response-1`。
- `cursor` 是由 Reader 解释的显式扩展。返回 `Page.NextCursor` 即可生成 `next` 链接。未知查询参数返回 400，避免过滤条件被静默忽略。
- 设置 `features.Options.OffsetPagination` 可启用 `offset`，它与任何 `cursor` 参数互斥。在授权和全部过滤条件之后应用 `Query.Offset`，有后续页时返回 `Page.NextOffset`。单独设置 `Catalog.CollectionPaging` 可开启 `/collections` 惰性分页。详见[分页读取要素与目录](pagination.zh-CN.md)。
- 设置 `features.Options.CRS` 可启用 Part 2 的 `bbox-crs` 和 `crs`。请在 `Page.CRS` 或 `Feature.CRS` 中返回实际输出 CRS，以便响应携带 `Content-Crs`。详见[配置 Features 多坐标系请求](features-crs.zh-CN.md)。
- 配置 `features.Options.Filter` 可启用 Part 3 的 `filter`、`filter-lang`、`filter-crs` 和 `/queryables`。引擎将 CQL2 Text 和 JSON 解析为 `Query.Filter.Expression` 中的类型化 AST，并用 AND 与既有条件组合。详见[使用 CQL2 过滤要素](features-filtering.zh-CN.md)。

重复解析列表请求时，先调用 `parse, err := options.PrepareQuery()`，检查错误后再使用 `parse(values)`。该函数保留配置快照，支持并发调用。API 引擎绑定集合时会完成准备。若要逐次校验传入的配置，可调用 `features.ParseQuery`。

`Next(ctx)` 每次返回一个独占要素，结束时返回 `io.EOF`。`features.Feature.ID` 接受字符串、`json.Number` 以及 Go 内建整数或浮点类型。引擎逐项流式编码，不缓存整页，并在结束后关闭迭代器。参考[可运行的 Reader 示例](../api/config_test.go)。

## 按时间筛选

Features、Maps 和 Coverages 的 `datetime` 接受 RFC 3339 时间点或包含两端的区间。开放起点可写作 `../2026-10-14T00:00:00Z`。在 URL 中，正时区偏移 `+01:00` 应编码为 `%2B01:00`。

小时使用两位数字，小数秒用英文句点分隔，默认使用大写 `T` 和 `Z`。引擎保留纳秒精度，因此 `.1234567890Z` 和 `.123456789Z` 表示相同的小数部分。时间点或任一区间端点在第 9 位小数后仍有非零数字，或时区偏移为 `+24:00` 等无效值时，引擎在调用 Reader 或 Renderer 前返回 400。

## 查看可用路由

路径均相对于 `BaseURL`。只有绑定了实际能力的资源才会注册路由。访问 `/api` 可查看当前快照的 OpenAPI 3.0.3 描述。

| 路由 | 方法 | 提供者或配置 |
| --- | --- | --- |
| `/`、`/api`、`/conformance` | GET 和 HEAD | 有效目录 |
| `/collections`、`/collections/{id}` | GET 和 HEAD | 已发布集合 |
| `/collections/{id}/items`、`/collections/{id}/items/{featureId}` | GET 和 HEAD | `features.Reader`（`Items` 和 `Item`） |
| `/collections/{id}/queryables` | GET 和 HEAD | `features.Options.Filter` |
| `/tileMatrixSets`、`/tileMatrixSets/{id}` | GET 和 HEAD | 已发布瓦片矩阵集 |
| `/collections/{id}/tiles`、`/collections/{id}/tiles/{tms}` | GET 和 HEAD | `tiles.Service` |
| `/collections/{id}/tiles/{tms}/{matrix}/{row}/{col}` | GET 和 HEAD | `tiles.Reader` |
| `/collections/{id}/map` | GET 和 HEAD | `maps.Renderer` |
| `/map` | GET 和 HEAD | `Catalog.Map` 且有已发布集合地图 |
| `/collections/{id}/coverage`、`/collections/{id}/schema` | GET 和 HEAD | `coverages.Reader` 和可选 Schema |
| `/collections/{id}/coverage/domainset`、`/collections/{id}/coverage/rangetype` | GET 和 HEAD | 成对配置的 `Service.DomainSet` 和 `RangeType` |
| `/processes`、`/processes/{id}` | GET 和 HEAD | 已发布处理过程 |
| `/processes/{id}/execution` | POST | `Validator` 以及 `Executor` 或 `Submitter` |
| `/jobs` | GET 和 HEAD | `JobLister` |
| `/jobs/{id}`、`/jobs/{id}/results` | GET 和 HEAD | `JobReader` |
| `/jobs/{id}` | DELETE | `Dismisser` |

`common.ValidID` 统一校验发布与请求的标识。它接受 Unicode、非数字矩阵 ID 和转义斜杠，拒绝空 ID、点段、控制字符和无效 UTF-8。

## 复用瓦片读取器或地图渲染器

启动[示例服务](../README.zh-CN.md#运行示例服务)。以下两个请求分别通过 OGC API Tiles 和 WMTS 读取同一张 512 x 128 瓦片。

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/tiles/local/10m/1/1' \
  -o tile.png
```

```bash
curl --fail \
  'http://127.0.0.1:8080/tiles/world/default/local/10m/1/1.png' \
  -o wmts-tile.png
```

将同一个 `tiles.Reader` 和 `maps.Renderer` 绑定到 `server.Handlers`，让新旧两套协议复用同一后端。

```go
handlers.GetTile = tiles.WMTS(tileReader)
handlers.GetMap = maps.WMS(mapRenderer, limits)
```

`tiles.Reader.ReadTile` 接收字符串矩阵 ID、`uint64` 行列、格式和资源 ID，返回 `response.Bytes` 或 `response.Stream`。调用 `tiles.FromWMTS` 转换规则矩阵元数据时，必须为 CRS 显式传入 `metersPerUnit`。矩阵 ID 不会隐式转换为数字 zoom。

WMS 桥接保留图层顺序、样式、维度以及归一化后的 XY 坐标范围。要发布 `/map`，请设置 `Catalog.Map` 并发布集合地图。默认 `bbox` 用于首页的 CRS84 范围，CRS 列表来自该服务。地图范围为二维。服务在发布时拒绝已知的三维 CRS，并按已知地理 CRS 的原生轴序校验范围。

请求 `/map` 时，可通过 `collections` 传入有序的本地集合 ID 或当前快照的完整集合 URL，它们会按顺序进入 `Request.Layers`。原始查询使用字面逗号分层，ID 内的逗号编码为 `%2C`。原来整体转义列表的客户端需改为逐项转义。`DecodedQuery` 中的逗号已是分隔符，含逗号的 ID 可使用路径段已转义的本地集合完整 URL。省略该参数时按 ID 顺序绘制全部集合地图。空选择、重复、未知或超过 `MaxLayers` 的请求返回 400，外部 URL 不会被抓取。集合地图不接受 `collections`。

集合和数据集地图链接都使用可协商 URL，调用者可通过 `Accept` 选择格式，`f` 参数也继续有效。如果客户端只指定 `width` 或 `height`，请在分配像素前按比例计算另一维度、执行尺寸预算，并返回实际尺寸、范围和 CRS。`Content-Bbox` 描述实际渲染范围。默认 CRS84 响应可以省略 `Content-Crs`。

## 读取覆盖数据

示例服务返回 CoverageJSON 格式的温度场。

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/coverage?subset=x(0:1),y(0:1)&properties=temperature'
```

覆盖查询省略 `bbox-crs` 时可传入按经纬度排列的四值或六值范围。显式选择已知 CRS 时，须使用对应的维度和原生轴序。

读取 profile 依据 draft 19-087 版本 `1.0.0rc4`。请先在服务中声明轴和字段。引擎解析 `bbox`、`bbox-crs`、`datetime`、`subset`、`subset-crs`、`properties`、`crs` 和 `f`，数据解码和重采样由后端完成。区间和切片可组合写作 `subset=x(1:10),time("2026-10-14T00:00:00Z")`。

`Schema` 承载外部提供的范围字段元数据。`DomainSet` 和 `RangeType` 必须作为非空 CIS JSON 对象成对提供。快照会复制它们并按元数据预算编码，同时发布可跟随链接。提供者须确保轴、单位和范围语义与覆盖数据响应一致。

## 分页浏览处理过程

请求 `/processes?limit=1&f=json`，然后沿返回的 `next` 链接继续访问直到该链接消失。`self` 和 `next` 都保留显式格式参数。默认每页 10 条，最大 1000 条。翻页期间保持相同的授权范围。参见[分页示例](release-v0.1.0-rc.2.zh-CN.md#验证分页)。

## 执行处理过程

为每个处理过程注册 `Validator`。引擎负责校验文档结构、重复键、参数名、必填输入、输出选择和传输模式。你的校验器负责校验 Schema 实例、基数和格式。未知 `mode` 和回调选项会被拒绝。

同步执行使用 `Executor`，异步执行使用 `Submitter` 和 `JobReader`，二者可按需实现其一或全部。客户端通过 `Prefer: respond-async` 请求创建作业，仅支持同步的过程会忽略该偏好。提交成功后返回 201、`Location` 响应头和作业状态。作业生命周期必须独立于提交请求的 Context，持久化、恢复和并发限制由外部作业系统负责。

省略 `outputs` 表示请求全部已声明的输出。若只执行过程且不返回任何输出，请传入 `"outputs":{}`，文档模式会返回 `{}`。`processes.Execute.Outputs` 使用 `json:"outputs,omitzero"`，Go 1.24 及以上版本在 JSON 编码时会保留 `nil` map 和非 `nil` 空 map 的区别。请在存储和自定义编码器中同样保留这一区别。详见[v0.2.1 发行说明](release-v0.2.1.zh-CN.md)。

如果省略 `OutputTransmission` 或传入空列表，`Service.Normalize` 在 `Prepare` 前后都默认使用 `value`。如需允许链接返回，请显式声明 `reference`。

当过程同时支持同步和异步时，`Prefer: wait=1, respond-async` 和 `Prefer: respond-async=""` 都会创建作业。偏好名称必须使用 ASCII 字符。引号内的扩展值（例如 `Prefer: example="alpha, respond-async, beta"`）不会触发异步执行。仅支持异步的过程总会提交作业。引擎只在采纳异步偏好时返回 `Preference-Applied: respond-async`。

| 返回选择 | 响应结果 |
| --- | --- |
| 单个 raw 值（默认） | JSON 值或内容流 |
| 多个 raw 值 | 顺序读取并在读取后关闭的 `multipart/related` 分段 |
| 全部 reference | 204 与 `Link` 响应头 |
| document | 受 8 MiB 默认上限约束的 JSON 对象 |
| 未完成作业的结果 | 404 与 `result-not-ready` 异常 |

大型二进制结果或带额外 `Content-Encoding` 的二进制内容请使用流或 `reference`。协议库不会抓取输入或 reference URL，也不创建调度线程或作业数据库。每次请求都要校验调用者对作业的可见性，引擎也会核对返回的 `ProcessID` 是否在当前快照中可见。

### 读取结果和撤销作业

客户端在执行请求中指定未知输出时返回 400。读取 `/jobs/{id}/results` 时，若已保存的输出已从当前过程声明中移除，引擎返回 500。请在服务端检查 `Plan.ProtocolError`，并对照保存的输出选择与当前过程声明。

发送 `DELETE /jobs/{id}` 时请携带 `Accept: application/json`。不存在或不可见的作业返回 404。对于可见作业，不兼容的 `Accept` 会在调用 `Dismiss` 前返回 406。例如，`Accept: application/json;q=0, application/json;profile=""` 要求显式提供空 `profile`，排除了普通 JSON。引擎在调用 `Dismiss` 前还会检查请求 Context。撤销结果必须保留已校验的作业 ID 和过程 ID。如果请求发出后连接中断，请在重试前先查询作业状态。

## 原子替换目录

使用 `api.Config{Catalog: publication.Load}` 创建一次引擎，然后调用以下函数发布新快照而不中断在途请求。校验失败时，旧快照继续保持生效。

```go
package application

import "github.com/mapseekai/ogc-api/api"

func Replace(publication *api.AtomicCatalog, catalog api.Catalog) error {
	next, err := api.NewSnapshot(catalog)
	if err != nil {
		return err
	}
	return publication.Publish(next)
}
```

不要在 `Publish` 返回后立即关闭旧连接池、客户端或后端资源。请保持它们存活，直到[在途响应结束](high-concurrency.zh-CN.md)。

`AtomicCatalog` 只覆盖单一可见域，不承担授权功能。多租户场景请实现 `CatalogProvider(ctx, scope)`，根据可信路由和身份选择已过滤的快照，不要从查询参数推断租户。发现文档默认返回 `Cache-Control: private, no-cache`。

## 处理响应所有权与协议边界

所有返回的 Payload、Iterator 或 Results 在返回时即转移所有权，即使同时返回了 error。请在成功、HEAD、304、取消和发送错误等所有退出路径调用一次 `Plan.Finish`。重复调用会返回相同结果，不会重复关闭资源。

使用 `common.ErrNotFound`、`common.ErrForbidden` 和 `common.ErrUnavailable`，以便 REST 和 WMS 或 WMTS 桥接将它们映射为安全的协议响应。私有错误原因只进入诊断信息。`OnFinish` 是宿主回调。回调或 `Close` 触发 panic 时，引擎会先关闭剩余输出并释放并发配额，再将异常传播给宿主。

接入时还需注意以下边界约束。

- `processes.Service.Prepare(maxDescriptionBytes int)` 要求正数字节预算，`api.NewSnapshot` 会使用剩余目录预算自动调用它。
- 执行文档中显式传入的 `response` 和 `transmissionMode` 必须使用允许的字符串枚举。`format.mediaType` 和 `format.encoding` 不能为 `null`，`format.schema` 须为字符串或对象。业务 `inputs` 是否允许 `null` 由你的过程校验器决定。
- Processes OpenAPI 将 JSON 原始输出描述为标量、数组、对象或 `null`，将二进制和 multipart 描述为 binary Schema，将引用输出描述为带 `Link` 的 204。
- 原始流和 multipart 保持惰性读取，元数据和 document 编码受字节预算约束。
- 仅为你已在部署环境验证过的符合性类添加 `Catalog.ConformsTo`。由于不生成 HTML `service-doc`，生成 OpenAPI 文档不会自动声明完整 OAS 类。详见[协议支持说明](compatibility.zh-CN.md)和[2026 年 10 月 15 日 CITE 测试记录](cite-results-2026-10-15.zh-CN.md)。

## 启用可选的资源策略

- 设置 `api.Config.RequireAccept` 或调用 `common.NegotiateIntersection` 可同时校验 `f` 和 `Accept`。未知格式返回 400，被排除的表示返回 406。默认仍以 `f` 为准。`Config.CustomizeProblem` 接收公开问题字段副本，并返回用于 `application/problem+json` 的 4xx 或 5xx 状态码和公开字段。
- 设置 `cql2.Options.QuotedPropertyNames` 或 `features.FilterOptions.QuotedPropertyNames` 可将 `"道路 名称"` 和 `"a""b"` 匹配到已声明的查询字段。转义引号只解码一次。
- 使用 `common.DatetimeOptions.Parse` 或设置 `features.Options.Datetime` 还可接受小写 `t` 和 `z`。`AllowLeapSecond` 只接受 UTC 6 月 30 日或 12 月 31 日的 `23:59:60`，只检查时间窗口而不查询历史闰秒表。
- 发送响应头前调用 `features.EncodeCollection` 可校验整页数据，请为条数、单项字节和整页字节指定正数上限。无论成功还是失败，编码器都会关闭页面。逐项流式发送继续使用 `features.Stream`。

## 下一步

- [接入 HTTP 服务](adapter-guide.zh-CN.md)，将 `api.Engine` 挂载到 `net/http`、Gin 或 Fiber。
- [处理条件读取与空结果](conditional-responses.zh-CN.md)，支持 `If-None-Match`、204 和 304 响应。
- [并发配置与资源预算](high-concurrency.zh-CN.md)，设置准入限制、超时和快照排空策略。
- [协议支持说明](compatibility.zh-CN.md)，查阅线协议规则、轴序和默认限制。
