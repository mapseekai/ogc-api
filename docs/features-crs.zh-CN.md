# 为 Features 配置多坐标系

[English](features-crs.md) · 简体中文 · [文档目录](README.zh-CN.md)

本指南说明如何为支持坐标变换的集合启用 [OGC API Features Part 2 1.0.1](https://docs.ogc.org/is/18-058r1/18-058r1.html)。业务 `Reader` 负责重投影、垂直基准转换和几何筛选；本库只解析 URL、验证类型化坐标系与能力并组织响应。

## 按集合启用多坐标系

`features.Options.CRS` 为 `nil` 时，集合保留 Part 1 行为。它拒绝 `crs` 和 `bbox-crs`，也不会从 WMS、Maps 或 Coverages 推断支持。

```go
package application

import (
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func CoordinateOptions() features.Options {
	wgs84, _ := common.CRSByURI(common.CRS84)
	latitudeFirst, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/4326")
	mercator, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/3857")
	return features.Options{CRS: &features.CRSOptions{
		Supported:  []common.CRS{mercator, wgs84, latitudeFirst},
		DefaultCRS: common.CRS84, // 独立于列表首项和 storageCrs。
	}}
}
```

将返回值传给 `features.Service.Options`。`common.CRSByURI` 仅识别 CRS84、CRS84h、EPSG 4326、EPSG 4979 和 EPSG 3857 的精确标准 HTTP URI，且不自动启用集合能力。其他标识返回 false，宿主需显式提供 `common.CRS{URI, AxisOrder, Dimensions, Geographic}`。本库不解析数字 SRID，也不互换短名、URN 或 HTTP 与 HTTPS 别名。URI 必须是安全的绝对 ASCII URI，不含凭据、fragment、非法转义或控制字符。

解析器支持二维和三维坐标，水平轴序支持 XY 或 YX，第三轴保留高程或深度语义。`Geographic` 表示度制经纬度；非地理坐标只校验有限数值、维度和有序范围，不按经纬度范围验证投影值，也不做 Mercator clamp。自定义投影的适用区域由后端判断。已知标准 URI 不能配置错误的轴序或维度。

## 为每个输入选择坐标系

三个 CRS 参数各司其职，互不替代。

| 参数 | Reader 字段 | 作用 | 默认值 |
| --- | --- | --- | --- |
| `bbox-crs` | `Query.BBoxCRS` | 解释输入 `bbox` 的原生轴序和维度，不改变输出 | 4 数按 CRS84，6 数按 CRS84h |
| `crs` | `Query.OutputCRS` | 选择所有输出 geometry-valued properties 的坐标系，适用于单要素与列表 | CRS84（除非集合选择 CRS84h） |
| `filter-crs` | `Filter.CRSDefinition` 与几何节点 `CRSDefinition` | 解释 CQL2 几何字面值，不改变 `bbox` 或输出 | 按字面值维度选 CRS84 或 CRS84h |

默认输出只能是 CRS84 或 CRS84h；省略 `DefaultCRS` 时取 CRS84。不能把投影坐标系设为隐式 GeoJSON 默认值，`storageCrs` 也不改变默认输出。

省略 `bbox-crs` 时，4 数按 CRS84、6 数按 CRS84h 解析，与输出无关。保留 Part 1 的六数解析不等于承诺三维输出或垂直转换；`Reader` 必须正确处理高度约束，不能把缺失的 Z 值假设为 0。显式 `bbox-crs` 必须位于集合 `Supported` 列表中且维度匹配；不带 `bbox` 单独传 `bbox-crs` 会返回 400。投影轴必须有序；只有地理经度轴允许跨反经线。

EPSG:4326 采用纬度优先，世界框是 `-90,-180,90,180`；`-180,-90,180,90` 属于 CRS84。EPSG:4979 是纬度、经度、椭球高；CRS84h 是经度、纬度、椭球高。

Part 3 额外过滤 CRS 通过 `FilterOptions.AdditionalCRS` 独立配置，且必须同时出现在集合 `Supported` 列表中。输出或 `bbox` 支持不代表支持 CQL2 求值。省略 `filter-crs` 时仍逐字面值使用 CRS84 或 CRS84h，不继承 `bbox-crs` 或 `crs`。纯 `cql2.Options` 使用非默认 CRS 时，必须同时提供一致的 `CRS` 和 `CRSDefinition`；精确坐标数字不经过 `float64`、换轴或重投影。

未知、空、非法、重复或未支持参数返回 400，URL 只解码一次。单要素路由仅接受 `f` 和已启用的 `crs`，拒绝 `bbox`、`bbox-crs`、过滤和分页参数。

以下示例使用上述配置，以纬度优先的 EPSG:4326 传入巴黎范围，并请求米制 EPSG:3857 输出。

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'bbox=48.8,2.2,48.9,2.4' \
  --data-urlencode 'bbox-crs=http://www.opengis.net/def/crs/EPSG/0/4326' \
  --data-urlencode 'crs=http://www.opengis.net/def/crs/EPSG/0/3857'
```

## 回报实际输出坐标系

1. 在返回结果前，转换每一个 geometry-valued property 及其 bounding box，不要只转换顶层 `geometry`。
2. 列表响应必须设置 `Page.CRS`（空页也必须设置）。Iterator 可以省略单个 `Feature.CRS`，编码器会采用 `Page.CRS`；若显式值与页声明冲突，则终止流。
3. 单要素响应必须设置 `Feature.CRS`。API 交付前会检查其与请求一致；缺失或不一致视为后端契约错误，不会把 200 正文误标为请求 CRS。错误页仍须关闭与取消。
4. 检查成功的 items、item、default 和 HEAD 响应是否包含 `Content-Crs: <URI>`。流开始后的错误由 `Plan.Finish` 记录，不改写已提交的状态码。

`Feature.CRS` 使用 `json:"-"`，GeoJSON 不会输出自定义 `crs` 成员。声明 CRS 后，编码器拒绝几何对象内的任何 `crs` 成员，包括同值、`null` 及嵌套集合中的声明。属性表中的同名字段仍是普通业务数据。Part 2 模式校验顶层 geometry 结构、有限数值、轴序范围、维度和 `bbox`，不校验拓扑或转换数值。依据 [Part 2 §6.3.3.2](https://docs.ogc.org/is/18-058r1/18-058r1.html#_output_format_considerations)，显式 `crs` 参数建立 GeoJSON prior arrangement，不禁止投影 GeoJSON，也不添加自造字段。接收方须按 `Content-Crs` 的原生轴序处理；跨域宿主应暴露该响应头。

`self` 和 `next` 链接保留 `crs`、`bbox-crs`、`filter-crs`、筛选和格式参数；元数据集合链接不继承要素参数。请求和 AST 不使用公共对象池，可长期保留；快照复制 `Supported`、`AdditionalCRS` 切片和 epoch 指针。

## 发布发现元数据与符合性

快照将完整 `Supported` 列表写入每个 Collection，列表嵌套条目与单 Collection 响应保持一致。宿主另外填写 `Metadata.CRS` 时，必须与能力配置一致。本库使用完整本地列表，不发布全局 `#/crs` 继承引用。

仅当所有要素使用同一存储 CRS 时，才在 `common.Collection.StorageCRS` 中声明该值，且它必须属于 `Supported`。混合存储或未知存储可以省略。动态坐标系可填写 `StorageCRSCoordinateEpoch`（有限的公历小数年，要求同时有 `StorageCRS`），该字段不是请求转换指令。

`features.CRSConformance` 是 Part 2 服务符合性 URI。配置解析器不会自动声明符合性。验证 `Reader` 后，可在 `Catalog.ConformsTo` 中显式加入该 URI，并确保所有 Features 集合都配置了明确的 CRS 策略。该声明属于部署断言，不是 OGC 认证。

## 验证坐标系处理

标准路径以 `/req/crs/` 为前缀。

| 要求 | 实现与契约 | 验证位置 |
| --- | --- | --- |
| 1 `crs-uri` 与推荐 1 | 安全绝对 URI、显式轴信息，不抓取注册表 | [common/crs_test.go](../common/crs_test.go) |
| 2 `fc-md-crs-list` A 与 B | 集合列表完整且包含标准输出默认 | [features/crs_test.go](../features/crs_test.go)、[api/catalog_test.go](../api/catalog_test.go) |
| 3 `fc-md-storageCrs` 与推荐 2 | 存储由宿主如实声明，支持 epoch，不推断 | [api/catalog_test.go](../api/catalog_test.go)、测试后端 |
| 4 `fc-md-storageCrs-valid-value` | `storageCrs` 必须属于集合支持列表 | [api/catalog_test.go](../api/catalog_test.go) |
| 5 `fc-md-crs-list-global` | 不适用，不发布全局列表或引用 | [api/catalog_test.go](../api/catalog_test.go)、本文 |
| 6 `fc-bbox-crs-definition` | 仅列表 `bbox-crs` 及 OpenAPI | [features/crs_test.go](../features/crs_test.go)、[api/openapi_test.go](../api/openapi_test.go) |
| 7 `fc-bbox-crs-valid-value` | 逐集合白名单；空、未知或重复返回 400，不调用 `Reader` | [api/features_test.go](../api/features_test.go) |
| 8 `fc-bbox-crs-valid-default-value` | 4 数或 6 数按 CRS84 或 CRS84h，不继承其他 CRS | [features/crs_test.go](../features/crs_test.go) |
| 9 `fc-bbox-crs-action` | 原生 bbox 和类型化 CRS 交 `Reader`；测试后端先转换再筛选 | [test/citefeatures/main_test.go](../test/citefeatures/main_test.go) |
| 10 `fc-crs-definition` | items 与 item 参数及 OpenAPI，item 使用严格参数集合 | [features/crs_test.go](../features/crs_test.go)、[api/openapi_test.go](../api/openapi_test.go) |
| 11 `fc-crs-valid-value` | 集合白名单，输入与输出独立 | [api/features_test.go](../api/features_test.go) |
| 12 `fc-crs-default-value` | 默认 CRS84 或 CRS84h，非首项或 `storageCrs` | [features/crs_test.go](../features/crs_test.go)、真实 HTTP |
| 13 `fc-crs-action` | 后端转换所有几何值，返回定义须匹配请求 | [api/features_test.go](../api/features_test.go)、真实 HTTP |
| 14 `geojson` | 显式非默认请求采用 prior arrangement，无自造 `crs` 成员 | [features/geometry_test.go](../features/geometry_test.go)、[api/features_test.go](../api/features_test.go) |
| 15 `ogc-crs-header` | items、item、default 和 HEAD 均输出 `Content-Crs` | [api/features_test.go](../api/features_test.go)、真实 HTTP |
| 16 `ogc-crs-header-value` | 尖括号 URI，不回显非法原始输入 | [api/features_test.go](../api/features_test.go)、[common/crs_test.go](../common/crs_test.go) |
| Part 3 交互 | 独立过滤能力、精确 AST 原生坐标、保持 AND 契约 | [cql2/geometry_test.go](../cql2/geometry_test.go)、[features/crs_test.go](../features/crs_test.go)、[api/features_test.go](../api/features_test.go) |
| 生命周期与回归 | retained request、并行快照、错误关闭及各协议原请求不变 | [api/features_test.go](../api/features_test.go)、[features/stream_test.go](../features/stream_test.go) |

运行竞态测试、消费方检查、模糊测试和基准测试。

```sh
go test -race ./common ./features ./cql2 ./api ./test/citefeatures
./scripts/check.sh --consumers
go test -run='^$' -fuzz='^FuzzCRSQuery$' -fuzztime=5s -parallel=2 ./features
go test -run='^$' -bench=BenchmarkCRS -benchmem ./features
```

`go run ./test/citefeatures` 默认只监听 `127.0.0.1:18090`。根 API 提供全球 2D 点与真实 EPSG:3857 存储区域数据；`/three-dimensional/` 提供真实 EPSG:4979 存储和不同高度点。两者如实声明 Part 2 能力，不声明 Part 3 或 CQL2 符合性。投影公式仅位于测试命令，不进入库依赖。自动整合入口使用 loopback 动态端口，发布本次 nonce、PID 和源码 revision 就绪身份并检查子进程活性。

独立测试包含 [官方 PROJ 示例](https://proj.org/en/stable/operations/projections/webmerc.html) 数值、EPSG:4326 轴序、EPSG:3857 正逆转换、第二几何属性、bbox 命中排除、反经线、3D 高度、保留缺失 Z 值和分页链接保留。这些测试不能替代官方 ETS。

官方 ETS 1.9 的 tag commit 为 `e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`，需从 Maven Central 下载 AIO JAR。在同一 shell 启动测试宿主并等待就绪后，分别运行两套公开集合（部分执行环境不跨调用共享 localhost）。

```sh
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/ --output .artifacts/cite-features-2d
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/three-dimensional/ --output .artifacts/cite-features-3d
```

runner 会核对 JAR 的 SHA256，保留 XML、HTML、EARL、命令、全部失败和跳过，并在断言失败时非零退出。不要因 `set -e` 在首个非零退出时漏跑另一套 API，应独立记录后汇总。

原版 ETS 1.9 AIO 存在资源打包冲突，会导致 EPSG:4326 世界 bbox 不换轴以及 EPSG:4979 条目缺失。使用标准 classpath 或 TEAM Engine 的项目 JAR 优先顺序可以解除这些资源错误，但仍存在六数 extent 硬限制、EPSG:4979 轴序与 Z 处理及坐标相等函数未断言等执行器缺口，不能把资源异常消失后的 PASS 当作完整三维数值证明。原版不利结果必须保留；不得削弱轴序或维度、删除数据、伪造 extent 或将修改版 ETS 冒充官方原版。双仓库锁定、最终源码宿主构建与两套 API 复现见 [CITE 接入指南](cite.zh-CN.md#features-part1part2与本地整合验证)，2D 与 3D 运行差异见 [发布验证记录](release-v0.1.0-rc.1.zh-CN.md)。

## 下一步

- 阅读 [Features CQL2 过滤](features-filtering.zh-CN.md)，配置 `FilterOptions.AdditionalCRS` 和 queryables。
- 阅读 [Features 与集合目录分页](pagination.zh-CN.md)，确认分页链接保留 CRS 参数。
- 阅读 [CITE 接入指南](cite.zh-CN.md)，获取测试宿主与整合运行说明。
