# v0.2.7 发行说明

[English](release-v0.2.7.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 29 日

## WMS 操作链接

客户端可在 XML 解码后的能力文档 GET 链接末尾直接追加请求参数。WMS 1.0.0、1.1.0、1.1.1 和 1.3.0 现在会为末尾带 `&` 的路径补上查询分隔符，并保留查询值末尾的 `?`。例如，向端点 `/wms?tenant=a?` 对应的链接追加 `SERVICE=WMS` 后，得到 `/wms?tenant=a?&SERVICE=WMS`。升级后请刷新能力文档缓存。

## 从 v0.2.6 升级

核心模块仍要求 Go 1.24.0 或更高版本。请在引用该库的模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.7
GOWORK=off go test ./...
```

- **服务发布。** 移除公开地址中的片段，字面量井号写成 `%23`。未绑定的静态资源返回 404。受限矩阵集的最大行号或列号为零时，请在发布前核对 [WMTS 限制](../KNOWN_ISSUES.zh-CN.md)。
- **空间请求。** 核对所选 CRS 的原生轴序和维度。Maps 的原始 `collections` 查询用字面逗号分隔 ID，ID 内的逗号编码为 `%2C`。声明要素 CRS 后，移除几何对象及嵌套集合内的几何级 `crs` 成员。请用精确的边界值测试坐标和包围盒。WFS 原始 GeoJSON 的 ID 应与[公开要素 ID](wfs-options.zh-CN.md) 一致。
- **后端和适配器。** 后端错误与 EOF 同时返回时，读取会失败。清理错误保留主错误的状态码，并可用于诊断。引擎会防止重复关闭流。调用 `Plan.Finish` 时传入从响应体实际读取的字节数和传输错误，发生短写时也遵循此规则。详见[适配指南](adapter-guide.zh-CN.md)。
- **要素查询。** API 引擎在绑定集合时准备查询规则。直接使用时可调用 `parse, err := options.PrepareQuery()`，检查错误后并发复用 `parse(values)`。规则变更后需重新准备。原有的 `features.ParseQuery` 仍会在每次调用时校验传入的选项。详见 [OGC API 指南](ogc-api.zh-CN.md)。
