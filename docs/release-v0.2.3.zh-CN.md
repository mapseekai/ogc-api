# v0.2.3 发行说明

[English](release-v0.2.3.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 21 日。宿主可以先检查 WFS 和 WCS 请求，再加载调用方有权访问的目录，并直接执行同一份请求。原有处理入口、Reader 契约和导入路径保持不变。

## 从 v0.2.2 升级

核心库仅依赖标准库，需要 Go 1.24.0 或更高版本。新增可选字段的公开结构体请按字段名赋值。在已导入 `github.com/mapseekai/ogc-api/api` 等子包的模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.3
GOWORK=off go mod verify
GOWORK=off go test ./...
```

[README 示例程序](../README.zh-CN.md)应输出 `200 Roads`。工作区和 HTTP 示例需要 Go 1.25 或更高版本。标签源码中的 Gin 和 Fiber 模块独立构建时仍依赖 v0.2.2。在两个示例模块中分别运行上述命令即可验证 v0.2.3。

## 如何选用新功能

- **WFS 请求**。调用 `wfs.Parse` 或 `wfs.ParseDecoded` 读取请求。选择器来自客户端，宿主须完成授权，再通过对应目录的 `Engine.HandleParsed` 执行。独立解析可能先于目录检查报告语法错误，并拒绝 `ACCEPTFORMATS` 中的空项。原有 `Handle` 保留校验顺序。
- **WCS 请求**。加载覆盖元数据前可调用 `ParsePolicy.Parse` 或 `ParseDecoded` 预校验。用相同策略的 `Service.HandleParsed` 执行，通过 `errors.Is` 判断参数错误。服务在绑定资源时检查原生坐标系、格式和范围交集。
- **数值过滤**。启用 `XMLFilter.ExactNumbers` 后，FES 的 Number 比较可保留 `9007199254740993` 等精确值。默认仍使用 float64。启用 `cql2.Options.AlwaysQuotePropertyNames` 后，Text 编码器会给所有字段名加双引号。
- **公开要素**。通过 `Collection.Publication` 统一 XML 名称和标识符，用 `PageEndpoint` 指定可信分页地址。可用 `GeoJSONID` 单独映射输出 ID。使用 `GeoJSON.RawFeatures` 时只需提供内部 ID 和完整 Feature，此模式与 `PreserveFeatures` 互斥。
- **发现文档**。用 `api.EncodeLandingPage` 或 `api.EncodeConformance` 单独编码指定链接或符合性类，分别限制字节数。`EncodeDiscovery` 仍生成整组文档。
- **WMTS**。将 `wmts.NewWebMercator` 返回的顺序传给 `CapabilitiesMetadata.MatrixOrder`。仅当瓦片边长为 256 像素且缩放范围在第 0 至 24 级内时声明 GoogleMapsCompatible。

配置和操作范围见[协议支持表](compatibility.zh-CN.md)。已有 WMTS 和 Features 套件限制仍然适用。服务认证需要在具体部署中另行验证。
