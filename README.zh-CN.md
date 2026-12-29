# ogc-api

[English](README.md) · 简体中文

使用 Go 构建空间数据服务，通过 OGC API、WMS、WMTS、WFS 或 WCS 发布数据。你只需实现数据读取、地图渲染或处理过程执行逻辑。本库负责校验请求、生成发现文档，并为 HTTP 服务准备响应。

[安装](#在-go-模块中安装) · [文档目录](docs/README.zh-CN.md) · [协议支持](#协议支持) · [Go 公共包](docs/public-api.zh-CN.md) · [变更记录](CHANGELOG.zh-CN.md)

## 运行示例服务

源码工作区需要 Go 1.25 或更高版本。在终端执行以下命令。

```sh
git clone --branch v0.2.7 https://github.com/mapseekai/ogc-api.git
cd ogc-api
go run ./examples/ogcapi
```

保持示例服务运行。打开另一个终端，请求原点要素。

```bash
curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items?bbox=-1,-1,1,1&limit=10'
curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items/origin'
```

第一个请求返回包含一个点的 GeoJSON `FeatureCollection`。第二个请求返回 `origin` 要素。打开[服务首页](http://127.0.0.1:8080/ogc/)或 [OpenAPI 文档](http://127.0.0.1:8080/ogc/api)可以查看可用操作。

### 渲染地图

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/map?bbox=-10,-5,10,5&width=400&height=200' \
  -o map.png
```

打开 `map.png`，预期看到一张 400 × 200 的图片。查看 JSON 响应时可使用 `curl -i`；保存图片并查看响应头时，可结合 `curl -D -` 和 `-o map.png`，避免把二进制内容打印到终端。

### 执行处理过程

```bash
curl --fail \
  -H 'Content-Type: application/json' \
  -d '{"inputs":{"message":"hello"},"response":"document"}' \
  'http://127.0.0.1:8080/ogc/processes/echo/execution'
```

`echo` 处理过程会返回以下 JSON 文档。

```json
{"result":"hello"}
```

瓦片、覆盖数据和异步作业的请求示例见[发布 OGC API 服务](docs/ogc-api.zh-CN.md)。在运行服务的终端按 `Ctrl+C` 停止示例。

### 排查示例问题

| 现象 | 检查项 |
| --- | --- |
| 端口 8080 被占用 | 使用 `OGC_ADDR=127.0.0.1:18080 go run ./examples/ogcapi` 启动服务，并在请求中改用端口 18080。 |
| 资源返回 404 | 从 `/ogc/` 出发跟随链接访问。示例发布的集合名为 `world`，接入指南中使用的是另一个 `roads` 示例。 |
| 过滤条件返回 400 | 运行 `curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items?name=Origin'`。示例支持 `name`，没有 `queryables` 链接。要启用 CQL2，请参阅[过滤指南](docs/features-filtering.zh-CN.md)。 |
| Go 提示工作区版本不匹配 | 本仓库工作区需要 Go 1.25 或更高版本。独立引入核心库的消费模块可以使用 Go 1.24。 |

## 在 Go 模块中安装

核心库只依赖 Go 标准库，需要 Go 1.24 或更高版本。在已有模块中安装 `v0.2.7`。

```bash
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.7
```

请导入具体子包，例如 `github.com/mapseekai/ogc-api/api`。模块根目录不包含 Go 包。升级说明见 [v0.2.7 发行说明](docs/release-v0.2.7.zh-CN.md)。

下面的程序不监听网络端口，直接读取服务首页。将其保存为 `main.go` 后运行 `go run main.go`，会打印 `200 Roads`。

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"

	"github.com/mapseekai/ogc-api/api"
)

func main() {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Roads",
		BaseURL: "https://example.org/ogc",
	})
	if err != nil {
		log.Fatal(err)
	}
	engine, err := api.New(api.Config{Catalog: api.Static(snapshot)})
	if err != nil {
		log.Fatal(err)
	}
	plan, err := engine.Handle(context.Background(), api.Input{
		Method: "GET", EscapedPath: "/ogc/",
	})
	if err != nil {
		log.Fatal(err)
	}
	body, readErr := io.ReadAll(plan.Body)
	if err := plan.Finish(int64(len(body)), readErr); err != nil {
		log.Fatal(err)
	}
	var page struct{ Title string }
	if err := json.Unmarshal(body, &page); err != nil {
		log.Fatal(err)
	}
	fmt.Println(plan.Status, page.Title)
}
```

示例缓冲了一个很小的 JSON 文档。返回大响应时，应将 `plan.Body` 流式写入客户端。无论客户端断开连接还是 HTTP 方法省略响应体，都要调用 `plan.Finish`。详见[接入 HTTP 服务](docs/adapter-guide.zh-CN.md)。

## 按目标选择接入路径

| 目标 | 阅读入口 |
| --- | --- |
| 发布 OGC API（Features、Tiles、Maps、Coverages、Processes） | [发布 OGC API 服务](docs/ogc-api.zh-CN.md)和 [Reader 测试示例](api/config_test.go) |
| 提供 WMS 或 WMTS 服务 | [接入 WMS 或 WMTS 后端](docs/provider-guide.zh-CN.md) |
| 提供只读 WFS 或 WCS 服务 | [协议支持说明](docs/compatibility.zh-CN.md)和 [Go 公共包](docs/public-api.zh-CN.md) |
| 接入自有 HTTP 路由 | [接入 HTTP 服务](docs/adapter-guide.zh-CN.md)（包含 net/http、Gin 和 Fiber 示例） |
| 配置请求与并发限制 | [并发配置与资源预算](docs/high-concurrency.zh-CN.md) |
| 运行测试与仓库检查 | [搭建开发环境](docs/dependency-baseline.zh-CN.md) |

## 协议支持

<!-- compatibility:start -->

| 范围 | 版本 / 绑定 | 状态 |
| --- | --- | --- |
| WMS GetCapabilities / GetMap / GetFeatureInfo | 1.0.0、1.1.0、1.1.1、1.3.0 · GET KVP | 请求、目录、XML 与端到端测试 |
| WMTS GetCapabilities / GetTile / GetFeatureInfo | 1.0.0 · GET KVP / REST | 请求、目录、XML 与端到端测试 |
| WFS GetCapabilities / DescribeFeatureType / GetFeature | 2.0.0，只读 | GET KVP 和 POST XML、GML 3.2、GeoJSON、ResourceId 和标量比较 |
| WCS GetCapabilities / DescribeCoverage / GetCoverage | 1.0.0，GET KVP | 原生 CRS 下北向上网格的窗口查询，GeoTIFF 由宿主编码 |
| OGC API Common | 1.0 · JSON 资源发现 / OpenAPI 3.0.3 文档 | 资源、快照、缓存与 HTTP 回归 |
| OGC API Features | Part 1 / 1.0.1 · 只读 GeoJSON 查询 | bbox、datetime、limit 截断、属性过滤、游标及显式 offset 扩展、流式结果；集合目录可选分页 |
| OGC API Features CRS | Part 2 / 1.0.1 · 显式多坐标系 profile | 原生轴序/维度、独立bbox/输出CRS、Content-Crs；实际转换由Reader负责 |
| OGC API Features Filtering | Part 3 / 1.0 · 有限 CQL2 请求 profile | Text/JSON typed AST、queryables、能力与资源校验；执行由 Reader 负责 |
| OGC API Tiles | Part 1 / 1.0 · 集合瓦片读取 / 规则矩阵 | 矩阵、Limits、格式协商、WMTS 共享后端 |
| OGC API Maps | 1.0 · 数据集/集合地图读取 profile | 集合选择、发现元数据、尺寸预算、CRS 元信息、WMS 共享后端 |
| OGC API Coverages | 19-087 / 1.0.0rc4 · 草案读取 profile | 覆盖读取、轴子集、字段选择、domainset/rangetype 与 schema |
| OGC API Processes | Part 1 / 1.0 · 执行与外部作业 profile | 同步 / 异步、raw / document / multipart、作业结果 |
| net/http | examples/nethttp 示例 | 真实 TCP 契约测试 |
| Fiber | v3.5.0 · examples/fiber3 示例 | 真实 TCP 与延迟流测试 |
| Gin | v1.12.0 · 共享 HTTP 接入示例 | 真实 TCP 契约测试 |

<!-- compatibility:end -->

部署前请先阅读[已知问题](KNOWN_ISSUES.zh-CN.md)。[发布标准](docs/release-policy.zh-CN.md)区分了库自身检查和 OGC 服务认证。WFS 与 WCS 仅支持只读请求，暂不支持要素写入。认证、存储、重投影和作业持久化由宿主应用负责。

## 许可协议

见 [MIT 许可协议](LICENSE)和[第三方声明](THIRD_PARTY_NOTICES.md)。
