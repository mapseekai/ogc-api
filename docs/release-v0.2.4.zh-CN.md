# v0.2.4 发行说明

[English](release-v0.2.4.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 21 日。本版为 WFS 新增可选的路由、过滤和输出配置。原有入口及零值默认行为保持不变。配置示例和校验规则见 [WFS 接入说明](wfs-options.zh-CN.md)。

## 从 v0.2.3 升级

核心库要求 Go 1.24.0 或更高版本。新增字段的公开结构体请按字段名赋值。在已导入 `github.com/mapseekai/ogc-api/wfs` 等子包的模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.4
GOWORK=off go mod verify
GOWORK=off go test ./...
```

工作区和 HTTP 示例要求 Go 1.25 或更高版本。标签源码内 Gin 和 Fiber 示例独立构建时仍固定使用 v0.2.3。在各示例模块中运行同一组命令即可升级到 v0.2.4。

## 接入选择

- 通过 `Stage` 或 `StageDecoded` 获取路由信息，完成授权后再调用 `Validate` 和 `HandleParsed`。已声明的扩展过滤参数由宿主校验和执行。
- 通过 `Publication.EncodedIDCollection` 指定独立于公开类型名的可回查 ID。用 `PageFilter` 为前后页链接转换已绑定的过滤条件。
- 用 `Field.FilterType` 单独指定过滤类型。可按需启用精确数值输出、保留十进制原始写法，或为嵌套 CQL2 逻辑运算加括号。
- 用 `RawGeoJSONFields` 替换原始 GeoJSON 的属性白名单，分别指定标量与数组元素类型。空 Point、混合维度和 null 几何分别控制。

[协议支持范围](compatibility.zh-CN.md)以及已有的 WMTS 和 Features 测试套件限制仍然适用。授权和数据库方言转换继续由宿主负责。
