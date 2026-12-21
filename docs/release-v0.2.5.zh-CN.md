# v0.2.5 发行说明

[English](release-v0.2.5.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 21 日。本版为 WFS 新增可选的分页、过滤和输出配置。原有入口及零值默认行为保持不变。配置示例和校验规则见 [WFS 接入说明](wfs-options.zh-CN.md)。

## 从 v0.2.4 升级

核心库要求 Go 1.24.0 或更高版本。新增字段的公开结构体请按字段名赋值。在已导入 `github.com/mapseekai/ogc-api/wfs` 等子包的模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.5
GOWORK=off go mod verify
GOWORK=off go test ./...
```

工作区和 HTTP 示例要求 Go 1.25 或更高版本。标签源码内 Gin 和 Fiber 示例独立构建时仍固定使用 v0.2.4。在各示例模块中运行同一组命令即可升级到 v0.2.5。

## 接入选择

- 逐个声明允许换行的扩展过滤参数。宿主可在拒绝多条 XML Query 前先查看类型名并授权。
- 允许 CRS84 查询窗口跨日期变更线。前后页链接均保留原窗口，Reader 负责解释西界大于东界的范围。
- 为 WFS 精确过滤与 CQL2 标量分别配置数字字节数和指数绝对值上限。请求和表达式的总大小限制仍生效。
- 通过原始 GeoJSON 属性白名单逐项允许对象、嵌套数组或精确标量。嵌套成员随整个属性公开。

[协议支持范围](compatibility.zh-CN.md)以及已有的 WMTS 和 Features 测试套件限制仍然适用。授权和数据库方言转换继续由宿主负责。
