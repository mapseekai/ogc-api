# 使用 CQL2 过滤要素

[English](features-filtering.md) · 简体中文 · [文档目录](README.zh-CN.md)

本指南说明如何在集合上启用 [OGC API Features Part 3 1.0](https://docs.ogc.org/is/19-079r2/19-079r2.html) 与 [CQL2 1.0](https://docs.ogc.org/is/21-065r2/21-065r2.html) 过滤解析与发现能力。如果 `Reader` 无法执行 CQL2 求值，请保持 `features.Options.Filter` 为 `nil`。

解析器负责校验类型并生成表达式树。业务 `Reader` 负责在已授权数据上执行求值。

## 声明可查询字段

在每个支持 CQL2 的集合上配置 `features.Options.Filter`。

```go
package application

import (
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/features"
)

func FeatureOptions() features.Options {
	return features.Options{
		FilterProperties: []string{"name"}, // 保留现有字符串属性参数。
		Filter: &features.FilterOptions{
			Queryables: map[string]features.Queryable{
				"name":       {Type: cql2.String, Title: "Road name"},
				"population": {Type: cql2.Integer},
				"observed":   {Type: cql2.Timestamp},
				"geom":       {Type: cql2.GeometryType, Format: "geometry-linestring", Role: "primary-geometry"},
			},
			// 只启用 Reader 真正能够执行的扩展运算符。
			Operators: []cql2.Operator{cql2.SIntersects, cql2.TIntersects},
			Limits:    cql2.Limits{MaxBytes: 32768, MaxDepth: 32, MaxNodes: 2048},
		},
	}
}
```

将 `FeatureOptions()` 传给服务后，访问 `/collections/roads/queryables` 可查看生成的 schema。`FilterProperties` 中的每一项都必须同时声明为字符串 queryable。`name` 继续接受 `?name=Main` 并放入 `Query.Properties`。其他 queryable 只能通过 `filter` 表达式查询，数值字段不会转入旧的 `map[string]string`。

请求通过统一的 AST 模型传递。

```text
URL 原始 query
  -> common.ParseQuery（单次 URL 解码、重复键、UTF-8 和大小检查）
  -> features.ParseQuery（参数策略与集合 queryables 类型检查）
  -> features.Request.Query.Filter.Expression（统一的 cql2.Expression 模型）
  -> 外部 Reader 或 Iterator（执行实际筛选）
```

CQL2 Text 和 CQL2 JSON 生成同一套 AST。`IN` 的候选值归一为 `Args[1:]`。`IS NOT NULL`、`NOT LIKE`、`NOT IN` 和 `NOT BETWEEN` 归一为 `Not` 包装。语言和显式 CRS 保留在 `features.Filter` 元数据中。不要将 `Property` 名称直接拼入 SQL。

返回的 request、AST、字面值和坐标数组不使用公共对象池，`Reader` 或 `Iterator` 可保留它们到 `Items`、`Handle` 和 `Plan.Finish` 之后。调用期间请保持共享配置只读。`Options.Defaults` 会复制可变 map 和 slice，`api.NewSnapshot` 会冻结配置和发现文档。

## 发送过滤请求

以下两个请求假设 `roads` 集合已按上文配置，且都会筛选 `population` 大于等于 1000 的要素。

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter=population >= 1000'

curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter-lang=cql2-json' \
  --data-urlencode 'filter={"op":">=","args":[{"property":"population"},1000]}'
```

默认语言是 `cql2-text`。默认策略同时允许 `cql2-text` 和 `cql2-json`。可以按集合限制为仅 Text，但 JSON 必须同时启用 Text。语言名称区分大小写，`cql` 或 `sql` 等值会返回 400。

`Query.Filter`、`BBox`、`Datetime` 和 `Properties` 全部按 AND 联合。`BBox` 保留 Part 1 对空几何、三维范围和反经线的语义，不要改写为 `S_INTERSECTS`。后端须按 CQL2 三值逻辑执行，仅保留 `TRUE` 结果并排除 `FALSE` 和 `NULL`。分页最后执行。请将 queryable 名称映射到已知后端字段，并以参数绑定方式传入字面值。

## 表达式支持范围

| 分组 | 支持的表达式 |
| --- | --- |
| 基础 | `AND`、`OR`、`NOT`、`=`、`<>`、`<`、`<=`、`>`、`>=`、`IS NULL`、`IS NOT NULL` |
| 可选比较 | `LIKE`、数值 `BETWEEN`、非空 `IN` 及其否定形式 |
| 空间 | 8 个标准运算符，要求已声明几何类型且坐标兼容 |
| 时间 | 15 个标准运算符，区分 instant 和 interval 操作数签名 |
| 属性比较 | 开启 `PropertyComparisons` 后允许标量属性与属性、字面值与属性、字面值与字面值比较 |

在 `Operators` 中逐个启用扩展运算符。标量比较默认仅接受属性与字面值比较。两种编码中的 `IS NULL` 和 `IS NOT NULL` 都接受受支持的属性、字面值和布尔表达式操作数。它们作为完整谓词或值的后缀解析，允许连续后缀，在 `AND` 和 `OR` 之前结合。`NOT` 仍作用于后续完整谓词。每层 `IS NULL` 和 `IS NOT NULL` 的 `Not` 包装都分别计入节点和深度限额。

函数、数组、算术、`CASEI` 和 `ACCENTI` 暂不支持，会被立即拒绝。请使用 `IS NULL`，不要使用 `= NULL`、JSON `null` 或裸 `NULL` 作为谓词。解析器校验语法和类型，拓扑和时间关系由后端计算。

依据 CQL2 Table 6，`T_CONTAINS`、`T_DURING`、`T_FINISHEDBY`、`T_FINISHES`、`T_MEETS`、`T_METBY`、`T_OVERLAPPEDBY`、`T_OVERLAPS`、`T_STARTEDBY` 和 `T_STARTS` 这十个时间运算符要求两侧均为 interval。其余五个允许 instant 与 interval 混合。interval 端点必须是字面值，粒度相同、起点不晚于终点且至少一端闭合。时间戳先执行严格 ASCII 词法检查，再执行日历和范围检查。它必须符合 `YYYY-MM-DDTHH:MM:SS[.fraction]Z`，小时固定两位，小数秒最多 9 位。Features queryables 目前只暴露 instant 字段，配置 interval 字段会报错。独立 `cql2.Options.Properties` 支持 `IntervalType`。

几何字面值坐标系请参考 [多坐标系配置](features-crs.zh-CN.md)。额外过滤 CRS 必须同时声明在 `FilterOptions.AdditionalCRS` 和集合 Part 2 `Supported` 列表中。保持原生轴序。多边形环必须闭合。`GeometryCollection` 至少包含两个同维度的简单几何成员。嵌套 collection、bbox 成员、`EMPTY`、非标准 GeoJSON `crs` 成员和混合维度会返回 400。`MultiPoint` 必须使用带括号的 position。

JSON 拒绝重复键、未知对象成员、尾随值、无效 UTF-8 和孤立 UTF-16 surrogate。Text 支持 Unicode 标识符、双引号属性、双单引号、反斜杠转义的单引号和反斜杠，以及 `\a`、`\b`、`\t`、`\n`、`\v`、`\f`、`\r` 控制转义。未知转义返回 400。

## 排查被拒绝的请求

- 仅向集合 items 路由发送过滤参数。单要素路由拒绝过滤参数。
- 发送 `filter-lang` 或 `filter-crs` 时必须同时提供 `filter`，单独出现会返回 400。
- 查询参数只进行一次 URL 编码。不要把 `filter-crs` 声明为旧属性过滤参数。
- 重复参数、未知字段、错误类型、未启用运算符、不支持的语言或不支持的 CRS 会返回 400（`InvalidParameterValue`），且不回显表达式。内部原因保留在 `common.Error.Cause` 中。
- 整体请求 URI 或查询超过 API 上限返回 414。过滤器自身预算超限返回 400。
- 硬上限限制过滤输入为 65,536 字节、嵌套深度为 64（包含解析栈），节点、JSON 值和坐标容器为 4,096。可以降低这些上限，但不能提高或设为负值。
- 数字令牌默认最多 1,024 字节，十进制指数绝对值默认不超过 1,024。直接使用 CQL2 包时可用 `cql2.Options.NumberLimits` 调整标量上限，坐标与表达式总预算保持不变。数值保持精确 `json.Number` 形式，不经 `float64` 转换。

## 发布 queryables 与符合性

每个启用的集合都会发布 `/collections/{id}/queryables`。该路由支持 GET 和 HEAD、`application/schema+json` 与 JSON 协商、ETag 和 304 响应以及既有缓存策略。Collection、FeatureCollection 和 HTTP `Link` 头都包含 `queryables` 关系。JSON Schema 采用 2020-12，`$id` 不含查询串，根为 object 且 `additionalProperties: false`。空间字段省略 `type` 和 `$ref` 并使用 `geometry-*` 格式。时间字段为带 `date` 或 `date-time` 格式的 string。

非标准 `x-ogc-filter-*` 和 `x-ogc-property-comparisons` 注解用于说明支持的语言、运算符和有限预算，不是符合性声明。仅当至少一个集合启用过滤时，OpenAPI 才会发布 queryables 和过滤参数。参数语言列表为已发布集合的并集，单集合能力以各自的 `queryables` 为准。

存在解析器不会自动向 `/conformance` 添加 Part 3 或 CQL2 符合性类。请先验证 `Reader` 语义，再通过 `Catalog.ConformsTo` 显式声明。该字段是部署断言，不是库认证。

## 需求与符合性矩阵

| 标准要求或符合性类 | 当前状态 | 说明与证据 |
| --- | --- | --- |
| Part 3 `/req/queryables/queryables-link` | 已按集合实现 | Collection、FeatureCollection 与 HTTP Link。`api/catalog_test.go`、`api/features_test.go` |
| `/req/queryables/get-queryables-op` | 已实现 | 路由、Schema JSON 协商、GET 和 HEAD、错误与缓存 |
| `/req/queryables/get-queryables-response` | 已实现 | 闭合 2020-12 profile，含标量、时间和空间 schema。`features/filter_test.go` |
| `/req/queryables-query-parameters/parameters` | 不宣称 | 仅保留显式字符串 `FilterProperties` |
| `/req/filter/filter-param` | 已在协议层实现 | 单次 URL 解码为类型化 AST，默认关闭 |
| `/req/filter/filter-lang-param` | 已实现 | 默认 Text，逐集合白名单，无效输入返回 400 |
| `/req/filter/filter-crs-wgs84` | 已实现 | 二维 CRS84 与三维 CRS84h |
| `/req/filter/filter-crs-param` | 标准地理 CRS 及显式 Part 2 CRS | `FilterOptions.AdditionalCRS`，保持原生轴序，不做重投影 |
| `/req/filter/mixing-expressions` | 统一 AND 契约 | 保留独立的 `BBox`、`Datetime` 与 `Properties` 交由 `Reader` 执行 |
| `/req/filter/get-functions-operation` 与响应 | 不适用 | 不支持 Functions，不发布 `/functions` |
| Part 3 §8.7 过滤语言 | 受限 CQL2 profile | 见下方 CQL2 各行 |
| `/req/filter/response` | 外部 `Reader` 责任 | 三值逻辑与实际筛选在库外执行 |
| `/req/features-filter/get-queryables-op` 与链接 | 已实现 | 仅限于已启用集合 |
| `/req/features-filter/filter-param` 与 `filter-lang-param` | 已实现 | 仅限 items 路由，单要素路由拒绝 |
| `/req/features-filter/filter-crs-param` | 有限 Part 2 和 3 绑定 | 独立于 `bbox` 和输出 CRS |
| `/req/features-filter/response` | 已实现解析与 400 | 执行由 `Reader` 负责 |
| CQL2 Basic、Text 和 JSON | 受限 profile | 统一 AST，不自动声明符合性 |
| CQL2 Advanced comparison | 逐运算符启用 | `LIKE`、数值 `BETWEEN`、非空 `IN` 与 `NOT` 包装。不支持 `CASEI` 和 `ACCENTI` |
| CQL2 Spatial | 逐运算符启用 | 8 个运算符，仅校验结构 |
| CQL2 Temporal | 逐运算符启用 | 15 个运算符，区分 Table 5 与 Table 6 签名 |
| CQL2 Property-property | 可选启用标量比较 | 使用已声明的 queryable 类型 |
| CQL2 Case、accent、array、functions 和 arithmetic | 不支持 | 立即拒绝 |

## 运行检查

以下独立运行的模糊测试命令在各工具链上都使用执行次数预算。CI 预算和失败重放步骤见 [模糊测试说明](dependency-baseline.zh-CN.md#运行和排查模糊测试)。

```sh
make tools
make fmt
./scripts/check.sh --consumers
go test -race -count=1 ./cql2 ./features ./api
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=30000x -parallel=2 ./cql2
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
go test -run='^$' -bench=BenchmarkParse -benchmem ./cql2
```

集成测试位于 `api/features_test.go`、`api/catalog_test.go` 和 `api/openapi_test.go`，覆盖延迟 Iterator 保留 AST、并行请求、取消、发布后变更、旧协议回归与模糊输入。完整日志写入 `.artifacts/check/`。

## 下一步

- 阅读 [为 Features 配置多坐标系](features-crs.zh-CN.md)，配置 `AdditionalCRS` 和输出 CRS 选项。
- 阅读 [Features 与集合目录分页](pagination.zh-CN.md)，了解过滤条件与游标或偏移分页的配合。
- 阅读 [开发环境与工具](dependency-baseline.zh-CN.md)，安装检查工具并重放模糊测试失败用例。
