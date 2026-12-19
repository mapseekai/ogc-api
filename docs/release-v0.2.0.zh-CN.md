# v0.2.0 发行说明

[English](release-v0.2.0.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 19 日。此版本新增只读 WFS 和 WCS 入口，扩展了宿主可选的协议兼容配置。核心模块只使用 Go 标准库，最低版本为 Go 1.24.0。

## 从 v0.1.0 升级

在已导入[公开子包](public-api.zh-CN.md)的 Go 模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.0
GOWORK=off go mod verify
GOWORK=off go test ./...
```

沿用原有导入路径和提供方接口。配置结构体新增了可选字段，按位置初始化可能导致编译失败，请改用字段名初始化。已有入口保留默认行为。[README 示例程序](../README.md#add-the-library-to-a-go-module)输出 `200 Roads`。

## 新增只读入口

| 包 | 请求与结果 | 宿主职责 |
| --- | --- | --- |
| [wfs](../wfs/engine.go) | WFS 2.0.0 支持 GET KVP 与 POST XML。可发现类型、获取字段定义并读取 GML 3.2 或 GeoJSON。 | 提供授权目录和字段。每次查询一种要素类型，按 ResourceId 或标量比较条件筛选并分页，保持 ID 稳定。坐标使用 CRS84 或 CRS84h。 |
| [wcs](../wcs/service.go) | WCS 1.0.0 支持 GET KVP。可获取覆盖描述并按窗口读取 GeoTIFF。 | 发布北向上的原生网格，读取并重采样窗口，填充覆盖范围外的像元并编码栅格。 |

每个响应计划都要调用 `Finish`，传输中断时也一样。限制和 GDAL 验证步骤见[协议支持表](compatibility.zh-CN.md)。本版不支持要素写入和锁定。

## 现有服务的可选配置

- 用 `server.NewWithOptions` 配置 WMS 和 WMTS 解析及异常规则。可发布 WMS 1.3.0 命名根图层，设置 WMTS 图层范围和矩阵顺序。已解码参数可直接传给 `Engine.HandleParams`。
- 用 `api.Catalog.ResolveCollection` 按需解析可见集合，用 `api.EncodeDiscovery` 生成分组发现文档和 OpenAPI。授权仍由宿主负责。
- 用 `features.EncodeCollection` 在发送响应头前校验有界整页。逐项传输继续使用 `features.Stream`。
- 可分别启用 CQL2 引号字段、严格时间解析、闰秒、格式与 Accept 联合协商及自定义 Problem Details。具体选项见[资源式 API 指南](ogc-api.zh-CN.md)。

## 示例与验证

源码工作区和框架示例要求 Go 1.25 或更高版本。打标签时，独立的 Gin 和 Fiber 模块依赖 v0.1.0，工作区使用本地源码。可在临时检出的仓库中运行以下命令，独立验证本次发布的版本。

```sh
for example in gin fiber3; do
  (
    cd "examples/$example" || exit 1
    export GOWORK=off
    go get github.com/mapseekai/ogc-api@v0.2.0 && go test -mod=readonly ./...
  ) || exit 1
done
```

[已知问题](../KNOWN_ISSUES.zh-CN.md)保留了 WMTS 像素异常断言差异和 Features 验证缺口。本次未重跑官方 ETS，也不声明 OGC 认证。发布依据见[发布标准](release-policy.zh-CN.md)。分发验证文件时请保留[第三方声明](../THIRD_PARTY_NOTICES.md)。
