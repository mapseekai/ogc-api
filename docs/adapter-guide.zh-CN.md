# 接入 HTTP 服务

[English](adapter-guide.md) · 简体中文 · [文档目录](README.zh-CN.md)

通过 HTTP 接入层将原始请求转发给 `server.Engine` 或 `api.Engine`，发送返回的 `response.Plan`，并在结束时调用 `Finish`。你需要先准备一个已初始化的引擎，以及 `net/http`、Gin 或 Fiber v3 等 HTTP 服务。

| 宿主 | 入口 | 请求与响应实现 |
| --- | --- | --- |
| 标准库 | [net/http](../examples/nethttp/main.go) | [Handler 和 APIHandler](../examples/internal/nethttp/handler.go) |
| Gin | [Gin](../examples/gin/main.go) | 通过 `gin.WrapH` 复用标准库 Handler |
| Fiber v3 | [Fiber](../examples/fiber3/main.go) | [私有 Handler](../examples/fiber3/handler.go) |

标准库和 Gin 共享的辅助包位于 `examples/internal/`。Fiber 在示例模块内使用私有函数 `ogcHandler`、`apiHandler` 和 `sendPlan`。请在你自己的模块中实现等价逻辑。如需同时发布两套协议，请参考[组合路由示例](../examples/ogcapi/main.go)。

## 绑定路由

标准库示例在路由边界选择协议类型。

```go
mux.Handle("/wms", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMS,
}))

mux.Handle("/wmts", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMTS,
}))

mux.Handle("/tiles/", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMTS,
	Binding:  owscore.REST,
}))
```

设置 `server.Config.AllowHEAD` 可让 WMS 和 WMTS 端点支持 HEAD。共享 `/ows` 端点请传入 `server.Endpoint{}`，由请求的 `SERVICE` 参数选择协议。`Scope` 应来自可信路由或认证身份。

## 将请求交给引擎

调用 `Handle` 前，按以下约定填充请求字段。

| 字段 | 取值方式 |
| --- | --- |
| `Input.Method` | 原始 HTTP 方法 |
| `Input.RawQuery` | 保留空值、重复键和转义字符的原始查询串 |
| `Input.EscapedPath` | 保留转义的原始请求路径 |
| `Input.Protocol` 和 `Binding` | 宿主路由指定的协议与访问方式（用于 `server.Engine`） |
| `Input.Scope` | 可信的授权范围 |
| `Context` | 生命周期覆盖业务回调和响应体读取的标准 Context |

每个请求按以下顺序处理。

1. 传入请求 Context、方法、`r.URL.RawQuery` 和 `r.URL.EscapedPath()`。重新拼接查询串可能丢失重复键和转义逗号。
2. 从池化框架缓冲区读取字符串时先做复制，确保它们在 `Plan.Finish` 前有效。保留路径中的字面加号，由引擎逐段解码一次。
3. 将 `Accept`、`If-None-Match`、`Accept-Encoding` 和 `Prefer` 的所有同名字段行按到达顺序用 `, ` 拼接。第一行 `Accept: */*` 后若还有 `Accept: application/json;q=0`，客户端就排除了 JSON。保留引号内的逗号。引擎在 8192 字节限制内忽略 `Accept` 列表中的空项，只有逗号和空格的列表会返回 406。执行处理过程时还需传入请求体和 `Content-Type`。

```go
accept := strings.Join(r.Header.Values("Accept"), ", ")
prefer := strings.Join(r.Header.Values("Prefer"), ", ")
```

4. 调用 `Handle`。在提交响应头前先处理 Go 错误。收到 `Plan` 后，即使 `ProtocolError` 含有诊断信息，也应使用 `Plan.Status`。

## 发送响应

以下包将 `api.Engine` 适配到 `net/http`。对于带 `/ogc/` 前缀的公开快照，请在该路径注册 `APIHandler(engine, "public")`。对于受保护的集合，请在每次请求中由认证中间件派生范围。

```go
package integration

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/response"
)

// APIHandler connects a resource-oriented engine to net/http. Use a trusted scope.
func APIHandler(engine *api.Engine, scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plan, err := engine.Handle(r.Context(), api.Input{
			Method: r.Method, EscapedPath: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery,
			Accept: strings.Join(r.Header.Values("Accept"), ", "), IfNoneMatch: strings.Join(r.Header.Values("If-None-Match"), ", "),
			AcceptEncoding: strings.Join(r.Header.Values("Accept-Encoding"), ", "),
			ContentType:    r.Header.Get("Content-Type"), Prefer: strings.Join(r.Header.Values("Prefer"), ", "),
			Body: r.Body, Scope: scope,
		})
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		writePlan(w, r, plan)
	}
}

func writePlan(w http.ResponseWriter, r *http.Request, plan *response.Plan) {
	body := &countingReader{Reader: plan.Body}
	defer func() {
		// Finish is idempotent; this fallback also cleans up a panicking Reader.
		_ = plan.Finish(body.n, errors.New("transport interrupted before completion"))
	}()
	for key, value := range plan.Headers {
		if strings.EqualFold(key, "Vary") {
			value = response.MergeVary(append(w.Header().Values("Vary"), value)...)
		}
		w.Header().Set(key, value)
	}
	w.WriteHeader(plan.Status)
	if r.Method == http.MethodHead || plan.Status == http.StatusNoContent || plan.Status == http.StatusNotModified {
		_ = plan.Finish(0, nil) // Cleanup errors are delivered to the observer.
		return
	}
	_, sendErr := io.Copy(w, body)
	if err := plan.Finish(body.n, sendErr); err != nil {
		// Headers are committed: abort the transfer instead of appending XML.
		panic(http.ErrAbortHandler)
	}
}

// io.Copy reports bytes written. A failed write can consume only part of a read.
type countingReader struct {
	io.Reader
	n int64
}

func (r *countingReader) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	r.n += int64(n)
	return n, err
}
```

传给 `Finish` 的是从响应体读出的字节数，包括短写或 panic 前已读取的数据。`io.Copy` 的返回值只统计已写出的字节。

启用 `AllowHEAD` 后，HEAD 返回对应响应头并关闭内容，不发送正文。响应头发出后若流传输失败，请使用 `http.ErrAbortHandler` 中止响应，不要再写出第二个错误文档。完整失败路径见 [writePlan](../examples/internal/nethttp/handler.go)。

## 适配 Fiber 延迟流

Fiber 可能在 Handler 返回后继续读取响应体。[Fiber 示例](../examples/fiber3/handler.go)通过 `SendStream` 移交 `asyncBody` 包装器，统计读取字节数，并在 fasthttp 的 `CloseWithError` 中调用 `Plan.Finish`。

请确保响应体和请求 Context 的生命周期覆盖实际发送过程。如果在移交前准备失败，请在 Handler 内调用 `Plan.Finish`。升级 Fiber 或 fasthttp 后，请运行[延迟读取测试](../examples/fiber3/handler_test.go)和共享 TCP 契约测试。

## 配置宿主中间件

在宿主服务中配置认证、CORS、限流、追踪、恢复中间件，以及读写和空闲连接期限。压缩中间件需根据 Payload 的 `ContentEncoding` 协调输出编码。将可信的公开服务地址传入 `WMSURL`、`WMTSURL` 和 `RESTBaseURL`。

Observer 的完成事件记录服务端传输结果以及 `BytesRead`。

## 测试接入层

启动本地回环 TCP 监听服务，并通过 `t.Cleanup` 注册清理动作。

- 对 WMS 和 WMTS 调用 `adaptertest.Run(t, factory)`。它测试版本、路由、元数据、像素查询、内容长度、HEAD、超时、客户端断开和资源释放。
- 对资源式 API 调用 `adaptertest.RunAPI(t, factory)`。它测试发现文档、要素、瓦片、地图、覆盖数据、同步和异步过程、作业、HEAD、304、204、大小限制和错误协商。请确保 204 和 304 响应不补入默认 `Content-Type`，也不发送正文。在 Fiber 示例中，`apiHandler` 与传统协议共用 `sendPlan`，复制请求字符串后使用，并且仅在 `Handle` 期间解码请求体。

使用竞态检测运行三个示例的接入测试：

```bash
go test -race ./examples/internal/nethttp
(cd examples/fiber3 && go test -race ./...)
(cd examples/gin && go test -race ./...)
```

## 下一步

- [发布 OGC API 服务](ogc-api.zh-CN.md)，配置 `api.Engine` 资源和快照。
- [接入 WMS 或 WMTS 后端](provider-guide.zh-CN.md)，实现 `server.Handlers` 回调。
- [处理条件读取与空结果](conditional-responses.zh-CN.md)，配置 `If-None-Match`、204、304 和 `Vary` 合并。
- [并发配置与资源预算](high-concurrency.zh-CN.md)，配置并发限制与超时。
