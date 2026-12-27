# 处理条件读取与空结果

[English](conditional-responses.md) · 简体中文 · [文档目录](README.zh-CN.md)

本指南说明如何在服务端适配器和 Provider 中接入 `If-None-Match`、`Accept-Encoding`、304 响应以及显式启用的 204 响应。该契约只组织请求、响应头和资源所有权，不提供内容缓存、压缩器、存储或授权系统。

## 转发条件请求头

将 `If-None-Match` 和 `Accept-Encoding` 传给 `api.Input` 或 `server.Input` 的同名字段。多个同名头行按逗号拼接。Fiber 适配器在保留前必须复制借用的头字符串。旧协议的 `server.Config.MaxHeaderBytes` 默认 16 KiB，用于限制 `If-None-Match`、`Accept-Encoding` 与 `Accept` 的合计长度；资源式 API 使用自身的总头预算。

引擎会将 `response.Conditions` 传入 WMS 地图、WMTS 瓦片、共享 `tiles.Request` 和 `maps.Request`。`tiles.WMTS` 和 `maps.WMS` 桥接会保留这些值。它们来自请求头而非 KVP 参数，不会被查询字符串覆盖。原有 `Reader` 和 `Renderer` 方法签名保持不变。

## 选择响应状态

| `Payload.State` | 正文与长度 | 使用时机 |
| --- | --- | --- |
| `response.Content`（零值） | Body 非 nil，允许零字节 | 默认值。零字节仍返回 200。条件命中时转换为 304。 |
| `response.NotModified` | Body 为 nil，长度为 0 | 后端已核查授权、版本和 `If-None-Match`。不读取正文，直接返回 304。 |
| `response.NoContent` | Body 为 nil，长度为 0 | 显式启用的操作出现合法空结果，返回 204。 |

若后端已确认调用方权限和当前验证器，可返回如下 `response.Payload`。

```go
payload := response.Payload{
	State: response.NotModified,
	Cache: response.Cache{ETag: `"content-style-version"`, CacheControl: "private"},
	Vary:  "Authorization, X-API-Key, Accept-Encoding",
}
```

`Payload.Validate` 保持普通内容校验，拒绝非 `Content` 状态。处理条件读取结果时请使用 `Payload.ValidateResult` 并声明策略。缺失瓦片、后端错误、格式不符或零字节文件都不能推断为 204。

`server.Config.AllowNoContent` 仅允许 WMS `GetMap` 和 WMTS `GetTile`（KVP 与 REST），默认关闭，不能用于 Capabilities 或 `FeatureInfo`。资源式 API 仅通过 `tiles.Service.AllowNoContent` 在具体 tileset 上启用 204。API Maps 允许返回 304 且无需渲染图片，但拒绝 204。这是宿主兼容策略，不代表 WMTS 标准一律要求 204。

## 在交付前复核访问权限

1. 先执行目录可见性检查、协议与坐标参数校验和业务回调，再比较验证器。
2. GET 和 HEAD 接受弱 ETag 比较和通配符 `*`。返回 `response.NotModified` 的后端必须确实收到了 `If-None-Match` 条件。
3. 配置 `server.Config.BeforeResponse` 或 `api.Config.BeforeResponse`，在成功读取后、交付前复核当前权限、停服状态与资源版本，包括 204 和 304。
4. 在 `BeforeResponse` 中返回错误，引擎会丢弃原结果并关闭正文。

`BeforeResponse` 仅作用于 GET 和 HEAD 读取。POST 和 DELETE 会跳过该钩子，避免副作用完成后再反转结果；写入授权应放在执行前。闭包应从请求 Context 读取身份和版本信息，不要依赖共享可变状态。此钩子不是数据库事务或网络交付锁。若需更强一致性，请持有资源版本或租约，并在延迟 Reader 内协作验证。不要把新 ETag 贴到旧正文上。

## 保持缓存条目彼此独立

OpenAPI 在 GET 操作上列出可选的 `If-None-Match`、200 和 304 上的可选 `ETag` 以及无正文的 304 响应。

`/processes` 默认每页返回 10 条，`limit` 范围为 1 到 1,000，`cursor` 是当前快照的非负索引。发布 1 到 10 个过程且未请求分页时沿用 `MetadataCacheControl`。默认使用预编码文档。显式指定 `f` 时，`self` 保留该格式，ETag 根据最终文档字节计算。过程数更多或显式指定分页参数时，响应改为 `Cache-Control: private, no-cache`，ETag 由 scope、规范路径、查询参数和表示字节生成。同一作用域内 `/%70rocesses` 与 `/processes` 共享验证器。空的 `limit` 或 `cursor` 返回 400。未发布过程时目录返回 404。

请为实际返回的字节选择编码和 ETag。本库不会解压或再次压缩 MVT 或 MLT。`Payload.Vary` 会与协议的 `Accept`、`Accept-Encoding` 以及适配器已设置的 `Authorization`、`X-API-Key` 等头合并，按大小写不敏感去重，且 `*` 优先。`Vary` 不是授权机制，私有数据仍需设置合适的 `Cache-Control`。

200 响应保留 `Content-Type`、`Content-Encoding`、长度与缓存元数据。204 和 304 不发送正文、`Content-Length` 和 `Content-Type`。304 保留所选表示的 `Content-Encoding`、`ETag`、`Last-Modified`、`Cache-Control` 与 `Vary`。普通内容命中条件时，引擎会直接关闭被丢弃的流而不读取正文。宿主必须在所有结果（包括 204、304、HEAD、取消和写入失败）上调用 [Finish](adapter-guide.zh-CN.md#发送响应)。重复调用 `Finish` 不会重复释放资源。

## 测试一次条件往返

启动 [示例服务](../README.zh-CN.md#运行示例服务)，携带当前验证器重复请求。预期返回 `304 Not Modified` 且无正文。

```sh
url=http://127.0.0.1:8080/ogc/collections/world
tag=$(curl -fsSI "$url" | awk 'tolower($1) == "etag:" {print $2}' | tr -d '\r')
curl -i -H "If-None-Match: $tag" "$url"
```

HTTP 条件顺序、弱比较与无正文语义遵循 [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) §§13.1.2、13.2.1、15.3.5 和 15.4.5。

## 下一步

- 阅读 [Web 框架接入指南](adapter-guide.zh-CN.md)，确认请求头转发和 `Plan.Finish` 调用方式。
- 阅读 [为要素与目录配置分页](pagination.zh-CN.md)，了解分页元数据的私有验证器规则。
- 阅读 [高并发部署与资源预算](high-concurrency.zh-CN.md)，确认请求头预算与在途流上限。
