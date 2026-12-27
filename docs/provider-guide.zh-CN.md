# 接入 WMS 或 WMTS 后端

[English](provider-guide.md) · 简体中文 · [文档目录](README.zh-CN.md)

使用 `server.Engine` 将自有地图和瓦片后端发布为 WMS 和 WMTS 服务。你需要准备描述资源的目录以及 `server.Handlers` 回调实现。引擎在调用业务代码前会先按目录校验每个请求。

## 试用示例端点

启动[组合示例服务](../README.zh-CN.md#运行示例服务)。先获取能力文档，确认其中包含 `world` 图层。

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities' -o wms.xml
```

请求 README 范围的地图。WMS 1.3.0 在 `EPSG:4326` 下采用纬度在前的轴序，因此第一个坐标是南纬。

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetMap&LAYERS=world&STYLES=&CRS=EPSG:4326&BBOX=-5,-10,5,10&WIDTH=400&HEIGHT=200&FORMAT=image/png' -o wms-map.png
```

从 `L00` 矩阵请求第 1 行、第 2 列的 256 x 256 瓦片。请给 URL 加上引号，确保 shell 把全部查询参数传给 `curl`。

```bash
curl --fail 'http://127.0.0.1:8080/wmts?SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=world&STYLE=default&FORMAT=image/png&TILEMATRIXSET=local&TILEMATRIX=L00&TILEROW=1&TILECOL=2' -o wmts.png
```

如果图片查看器无法打开输出文件，请检查响应头和正文。WMS 可能在 HTTP 200 状态码下返回 XML 异常。请对照能力文档核对请求的 CRS 和格式。

## 构造 WMTS 引擎

以下包发布 `world` 图层、`default` 样式和 `L00` 矩阵（三列两行）。请将 `WMTSURL` 替换为服务的公开地址。

```go
package integration

import (
	"context"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
	"github.com/mapseekai/ogc-api/wmts"
)

func NewTileEngine(
	readTile func(context.Context, *wmts.TileRequest) (response.Payload, error),
) (*server.Engine, error) {
	catalog := wmts.Catalog{
		Service: owscore.Service{Title: "Tile service"},
		Layers: map[string]wmts.Layer{
			"world": {
				Title:        "World",
				DefaultStyle: "default",
				Styles: map[string]owscore.Style{
					"default": {Title: "Default"},
				},
				Formats: []string{"image/png"},
				MatrixSets: map[string]wmts.MatrixLink{
					"local": {},
				},
			},
		},
		MatrixSets: map[string]wmts.MatrixSet{
			"local": {
				Title: "Local grid",
				CRS:   "urn:ogc:def:crs:EPSG::3857",
				Matrices: map[string]wmts.Matrix{
					"L00": {
						ScaleDenominator: 1000,
						TopLeftCorner:    [2]float64{0, 1000},
						TileWidth:        256,
						TileHeight:       256,
						MatrixWidth:      3,
						MatrixHeight:     2,
					},
				},
			},
		},
	}
	snapshot, err := server.NewSnapshot(nil, &catalog)
	if err != nil {
		return nil, err
	}
	return server.New(server.Config{
		Catalog:  server.Static(snapshot),
		WMTSURL:  "http://127.0.0.1:18080/wmts",
		Handlers: server.Handlers{GetTile: readTile},
	})
}
```

传入从文件、缓存或对象存储读取并返回 PNG Payload 的 `readTile` 回调。可先测试第 2 列、第 1 行。第 3 列超出矩阵范围，会被引擎拒绝。

接入 WMS 时，请将 `*wms.Catalog` 作为 `server.NewSnapshot` 的第一个参数，并注册 `GetMap`。如需同时发布两种协议，请传入两份目录。参见 [demo.Config](../examples/demo/demo.go)，了解 REST 模板和四个回调的组合方式。

## 选择内容回调

每个回调接收标准 `context.Context`，返回 `(response.Payload, error)`。

| 回调 | 请求类型 | 输入内容 |
| --- | --- | --- |
| `GetMap` | `*wms.MapRequest` | 图层顺序、样式、CRS、范围、维度、宽高和格式 |
| `GetWMSFeatureInfo` | `*wms.FeatureInfoRequest` | 地图请求、查询图层、像素位置和输出格式 |
| `GetTile` | `*wmts.TileRequest` | 图层、样式、矩阵集、矩阵、行列和维度 |
| `GetWMTSFeatureInfo` | `*wmts.FeatureInfoRequest` | 瓦片请求、像素位置和信息格式 |

请保持请求顺序。查询存储前，先对照[协议支持说明](compatibility.zh-CN.md)核对轴序和矩阵规则。

使用 `owscore.Dimension` 声明单位、默认值、可选值以及 `Current`、`MultipleValues` 和 `NearestValue` 规则。自定义时间区间和近邻选择请实现 `Validate(context.Context, string)`。WMS 校验会把解析结果按图层写入 `MapRequest.LayerDimensions`，并为要素信息查询补充默认 `InfoFormat`。WMTS 校验会把结果写入 `TileRequest.Dimensions`。共享维度验证闭包必须并发安全。

## 返回字节切片或流

在回调中返回内存字节切片或流式 Reader。

```go
package integration

import (
	"io"

	"github.com/mapseekai/ogc-api/response"
)

func PNGBytes(data []byte) response.Payload {
	return response.Bytes("image/png", data)
}

func PNGStream(body io.ReadCloser, size int64) response.Payload {
	payload := response.Stream("image/png", body, size)
	payload.Cache.ETag = `"tile-revision-42"`
	payload.Cache.CacheControl = "public, max-age=3600"
	return payload
}
```

已知字节数时请传入精确长度，以便 `response.Plan` 输出 `Content-Length`。未知长度流请传入 `response.UnknownLength`（`-1`）。长度为 `0` 表示空内容。`Cache` 还支持 `LastModified`，`Payload` 还支持 `ContentEncoding`。媒体类型和响应头值由引擎校验。

返回 Payload 即移交所有权给引擎和接入层，即使同时返回了 error。`response.Bytes` 引用的切片在 `Plan.Finish` 完成前必须保持只读，流在移交后保持打开。始终按指针传递 `response.Plan`，读完响应体后再调用 `Finish`，并通过 `OnFinish` 执行观察或清理。在 HEAD、204、304 和发送错误等所有退出路径上都应调用一次 `Finish`。

请将请求 Context 传给阻塞的存储调用以便及时响应取消，并在宿主服务中配置 `WriteTimeout` 等连接期限。204 和 304 响应见[处理条件读取与空结果](conditional-responses.zh-CN.md)。

## 发布目录与配置授权

请确认每个公开声明的图层、样式、矩阵集和格式都有可用后端，并为能力文档设置可信的公开服务地址。

- 固定目录请使用 `server.Static`。
- 多授权范围场景请实现 `CatalogProvider(ctx, scope)`，按可信范围返回过滤后的快照。应用身份可通过请求 Context 传递。
- 动态更新目录时，可通过 `atomic.Pointer[server.Snapshot]` 或现有缓存切换快照。先构造并校验新快照，再替换当前引用。

默认使用 `server.Managed` 模式，由目录和已注册回调生成能力文档 XML。如需返回预编码 XML，请选择 `server.Encoded` 并注册 `EncodedCapabilities`。该回调接收 `server.CapabilitiesRequest`，引擎会校验内容类型、字节上限、XML 根节点、命名空间和版本。如果目录声明了 `UpdateSequence`，请实现 `CompareUpdateSequence(requested, current)`，返回负数、零、正数或错误。

## 处理错误、超时和观察事件

面向客户端的错误请使用 `owscore.Fail(kind, locator, safeMessage)`。引擎会将内部错误转换为安全的异常文档，避免将内部诊断信息暴露给客户端。

`Config.Timeout` 覆盖目录查找、业务回调和正常响应体读取。错误文档在父请求 Context 下享有独立的 1 秒读取窗口，并继续继承父请求取消。

| 事件 | 含义 |
| --- | --- |
| `reject` | 并发配额已满，请求被拒绝 |
| `start` | 请求已取得并发配额 |
| `business` | 协议分派结束。校验失败时也会发出该事件，此时可能尚未调用内容回调。 |
| `handoff` | 响应计划交付接入层 |
| `finish` | 服务端传输和资源清理结束 |

正常执行一次内容回调并发送响应时，事件依次为 `start`、`business`、`handoff`、`finish`。如果唯一的并发配额仍由第一份计划占用，第二个请求只触发 `reject`。宿主仍须对每份收到的计划调用 `Finish`，包括被拒请求的计划。

Observer 实现必须并发安全且及时返回。`ProtocolError` 保存协议结果，`Error` 记录处理和传输错误，`BytesRead` 记录从响应体读取的字节数。外部钩子发生 panic 时，引擎会先释放自身仍持有的 Payload，再将异常传播给宿主。已交付的 Plan 由接入层负责清理。

## 下一步

- [接入 HTTP 服务](adapter-guide.zh-CN.md)，挂载引擎并运行 TCP 接入测试。
- [发布 OGC API 服务](ogc-api.zh-CN.md)，让资源式 API 与 WMS 或 WMTS 复用同一 `tiles.Reader` 或 `maps.Renderer`。
- [分页读取要素与目录](pagination.zh-CN.md)，配置 `Catalog.CollectionPaging` 和 `features.Options.OffsetPagination`。
- [处理条件读取与空结果](conditional-responses.zh-CN.md)，返回 204 和 304 响应。
