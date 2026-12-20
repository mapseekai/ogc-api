# v0.2.2 发行说明

[English](release-v0.2.2.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 20 日。宿主可直接发布集合元数据、传入已解码的查询并复用带类型的过滤表达式。核心库仍要求 Go 1.24.0 及以上版本，只使用标准库。导入路径和 Reader 接口保持不变。

## 从 v0.2.1 升级

请求、配置和要素结构体新增了可选字段。使用按位置赋值的结构体字面量时，请改为指定字段名。在已导入 `github.com/mapseekai/ogc-api/api` 等公开包的模块中执行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.2
GOWORK=off go mod verify
GOWORK=off go test ./...
```

[README 示例程序](../README.zh-CN.md)应输出 `200 Roads`。工作区和 HTTP 示例要求 Go 1.25 及以上版本。v0.2.2 源码包中的 Gin 和 Fiber 示例独立构建时仍依赖 v0.2.1。请在各示例模块中运行上方命令验证已发布的新版本。

## 接入方式

- [集合和 OpenAPI 文档](api-publication.zh-CN.md)。把已授权的元数据交给 `api.EncodeCollection` 或 `api.EncodeCollectionPage`。用 `api.EncodeOpenAPI` 描述操作不会注册运行时路由。宿主继续控制可见范围和访问权限。
- [已解码查询](compatibility.zh-CN.md)。在 `api.Input.DecodedQuery` 和 `RawQuery` 之间二选一。解码前限制原始字节数。调用 `wcs.Service.HandleDecoded` 时保留参数顺序，标识符中含字面逗号时用 `DecodedParameter.Items` 标明列表边界。
- [CQL2](cql2-extensions.zh-CN.md)。用 `ParseWithSource` 读取字面量位置，用 `EncodeText` 限制输出大小。静态属性表 `Properties` 与回调 `ResolveProperty` 互斥。Text 方言需显式启用。错误仍匹配 `ErrInvalid`，只有 `ErrUnsupported` 表示能力未启用。
- [WFS](wfs-options.zh-CN.md)。GET 和 POST 可共用 XML 过滤引用映射。要保留要素 ID 与数字原文，请提供与 Reader 字段一致的完整 GeoJSON 要素，并启用 `GeoJSON.PreserveFeatures`。
- [协议响应](compatibility.zh-CN.md)。将服务使用的异常策略传给 `wfs.EncodeException` 或 `wcs.EncodeException`。用 `errors.Is` 判断 WMS 参数错误的具体原因。WMTS 模板的 `FixedQuery` 只填可信的公开参数，请勿在公开 URL 中包含凭据。

支持的操作见[协议支持表](compatibility.zh-CN.md)。WMTS 与 Features 的历史套件限制仍然适用。WFS 和 WCS 的本地互操作测试不能替代服务认证。
