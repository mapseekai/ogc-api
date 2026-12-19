# v0.1.0 发行说明

[English](release-v0.1.0.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 19 日。首个 Go 模块正式版，适合在已有应用中接入 OGC 接口。核心模块仅使用标准库，需要 Go 1.24.0 或更高版本。

## 安装或升级

在已导入本库的 Go 模块中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.1.0
GOWORK=off go mod verify
GOWORK=off go test ./...
```

导入 `api`、`server` 等[公开子包](public-api.zh-CN.md)。[入口页示例](../README.md#add-the-library-to-a-go-module)预期输出 `200 Roads`。也可直接运行 `go run github.com/mapseekai/ogc-api/examples/ogcapi@v0.1.0`，按[快速开始](../README.zh-CN.md#快速开始)发送请求。

## 从 rc.2 升级

运行时代码和公开声明保持不变，沿用原有后端接口和导入路径即可。本次增加 WMTS 像素边界回归测试，并明确库发布与服务认证的区别。从 rc.1 升级时，请先查看[分页、缓存与错误处理的变化](release-v0.1.0-rc.2.zh-CN.md)。

源码工作区和框架示例需要 Go 1.25 或更高版本。打标签时，独立的 Gin 和 Fiber 模块固定依赖 rc.2，工作区使用本地核心。要独立验证 v0.1.0，请在临时源码副本的根目录运行以下命令。

```sh
for example in gin fiber3; do
  (
    cd "examples/$example" || exit 1
    export GOWORK=off
    go get github.com/mapseekai/ogc-api@v0.1.0 && go test -mod=readonly ./...
  ) || exit 1
done
```

主版本仍为零。请固定依赖版本，升级前查看[变更记录](../CHANGELOG.zh-CN.md)。

## 发布范围

[协议支持表](compatibility.zh-CN.md)列出 WMS、WMTS、资源发现、只读 Features、集合瓦片、地图、覆盖数据草案读取和过程执行。应用负责授权、存储、过滤求值、坐标转换、渲染和作业持久化。本版不包含要素写入、WFS 和 WCS。

[发布标准](release-policy.zh-CN.md)分别规定 Go 工程检查和部署符合性证据的要求。[已知问题](../KNOWN_ISSUES.zh-CN.md)保留了 WMTS 异常码差异、Features 官方失败和开发套件局限。本版未重跑官方 ETS，也未取得 OGC 认证。再分发验证资源时请保留[第三方声明](../THIRD_PARTY_NOTICES.md)。
