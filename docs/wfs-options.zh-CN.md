# WFS 过滤引用映射与 GeoJSON 输出

[English](wfs-options.md) · 简体中文 · [文档](README.zh-CN.md)

## 映射公开的 FES 引用

通过 [`Config.XMLFilter`](../wfs/filter.go) 的回调配置公开引用。XML POST 与内嵌 FES `FILTER` 的 GET 请求共用这些回调。回调为 nil 时，采用内置的字段名或 ID 映射。

回调接收 `XMLReference`，其中包含原始集合 ID、XML 解码后的引用、去除外部空白的本地名和命名空间 URI。最内层的 XML 前缀声明优先于 GET 的 `NAMESPACES` 绑定。没有前缀时，命名空间 URI 为空。`ResourceId` 包含冒号时，第一个冒号前的内容是前缀。

`ValueReference` 返回已声明字段的原始名称。引擎按字段类型校验比较值。`ResourceID` 返回所选集合的原始 ID 和要素的稳定 ID。引擎校验两个 ID，按首次出现顺序去重。对于独立的 KVP `RESOURCEID` 参数，传入 WFS 生成的要素 ID。

应用命名空间内已声明的字段名，以及有效的 WFS 要素 ID，必须保留原有含义。未绑定的前缀、别名冲突、无效映射结果和回调错误都会使引擎返回定位到 `FILTER` 的 `InvalidParameterValue` 异常。回调的错误信息保留在服务端。回调可能被并发调用，并接收请求的 context。宿主负责选择已授权的目录和 Reader。

## 保留 Reader 返回的 GeoJSON

开启 [`Config.GeoJSON.PreserveFeatures`](../wfs/feature.go)，并为每项结果设置完整的 `Feature.GeoJSON`。同时填写原有的 ID、几何和属性字段。Reader 将原始字节的所有权随页转交给引擎。扩展字段应只包含可公开的值。

原始 Feature 的 `id` 必须是字符串或数字，与公开的 GeoJSON ID 匹配。默认使用 Reader 的 `Feature.ID`。配置 `Config.GeoJSONID` 后使用回调返回值。例如将 `42` 映射为 `roads.42` 后，原始 `id` 应为 `"roads.42"`。数字的原始写法须与公开 ID 完全一致，`42` 和 `42.0` 不能互换。GML 标识和 `RESOURCEID` 筛选仍基于 Reader 的内部 ID。几何和属性也必须与 Reader 返回的值相同。对象键的顺序可以不同。引擎按原始拼写比较数字，按解码后的内容比较字符串。Reader 未提供属性时，`properties` 可以为 null。`bbox` 的坐标维度必须与集合一致。

编码器保留原始 ID 的类型、数字的写法和公开的扩展字段，并压缩空白、转义 JSON 字符串。引擎校验整页后再返回响应，发现无效要素时返回异常。`GeoJSON.MaxFeatureBytes` 限制每个保留要素的字节数，计入输入空白和输出转义。零值采用 `MaxResponseBytes`，后者也限制整个集合。

开启 `Config.GeoJSON.OmitLinks` 可省略 GeoJSON 集合的分页链接。两种模式下，引擎均生成计数和时间戳。`hits` 和零数量请求返回空的 `features` 数组。配置为零值时，引擎生成 WFS 要素 ID、编码属性并提供分页链接。

## 在校验选择器之前授权

当请求同时存在权限问题与选择器错误，且宿主需要优先返回授权结果时，使用 [Stage 或 StageDecoded](../wfs/stage.go)。

1. 调用 `wfs.Stage(ctx, input, limits, "cql_filter")`，或将解码后的参数按原顺序传给 `StageDecoded`。宿主须在解码前限制原始字节数。第一阶段检查请求结构、重复键、参数名和预算。XML 结构错误可能在此处返回。
2. 将 `Operation()`、`TypeNames()`、`Namespaces()` 和 `ResourceIDs()` 视为未经验证的路由信息。宿主完成授权并选择受限目录。拒绝访问时直接返回。
3. 调用 `staged.Validate(ctx)`，再用 `engine.HandleParsed(ctx, parsed)` 绑定目录并执行。两步都不会重读请求体。每份响应计划都需要调用 Finish。

在 `Config.FilterExtensions` 中声明相同的扩展参数名。宿主负责校验并执行扩展过滤条件。Reader 通过 `Query.FilterExtension` 获取大写参数名和已解码的值。宿主过滤、FILTER、BBOX 和 RESOURCEID 只能出现一项。原有 `Parse` 和 `ParseDecoded` 只接受标准参数。

## 公开 ID 和带过滤条件的分页

将 `Publication.EncodedIDCollection` 设为稳定的公开集合标识。例如集合标识 `001abc` 和 Reader ID `42` 生成 `f_001abc.NDI`。后缀采用不带填充的 base64url 编码。该 ID 可用于 RESOURCEID 和 FES ResourceId 查询。标识替换生成 ID 中的公开类型名，不能与其他集合的 ID、类型名或标识重叠，也不能与 `FeatureIDPrefix` 同时设置。

通过 `Config.PageFilter` 把绑定后的 FES 条件转换成前后页链接使用的等价扩展参数。例如，将 Reader 实际执行的表达式放入 `wfs.FilterExtension{Name: "cql_filter", Value: text}` 后返回。返回零值可保留 FILTER。引擎控制目标地址、偏移和查询预算。`LowercasePageKeys` 只转换生成的键名。宿主须先处理 PageEndpoint 中的固定参数。

## 分阶段解析与分页限制

若分阶段处理请求，在两个入口使用相同的过滤和窗口配置。

```go
cfg.FilterExtensions = []string{"cql_filter", "single_line"}
cfg.MultilineFilterExtensions = []string{"cql_filter"}
cfg.AllowCrossingBBox = true
opts := wfs.StageOptions{
	FilterExtensions:          cfg.FilterExtensions,
	MultilineFilterExtensions: cfg.MultilineFilterExtensions,
	AllowCrossingBBox:         cfg.AllowCrossingBBox,
	DeferQueryCount:           true,
}
staged, err := opts.Stage(ctx, input, limits)
```

检查错误后，用 `staged.TypeNames()` 查看各 Query 的类型和命名空间。该信息只用于路由。宿主可直接拒绝未授权请求。已授权时仍要调用 `Validate`，多条 Query 会在进入 Reader 前失败。缺少 Query、XML 结构错误或正文超限仍在第一阶段失败。已解码的 GET 参数可用 `opts.StageDecoded`。

此例只允许 cql_filter 携带 CR 或 LF。发送 GET 时对参数值做一次 URL 编码。生成分页链接时，`PageFilter` 返回解码后的文本，库负责转义。保持原有重复键、选择器互斥和链接大小检查。

对于 `bbox=170,-1,-170,2`，Reader 应查询从 170°E 向东越过日期变更线到 170°W 的区域。不得将两个经度重新排序。集合元数据边界仍要求西界不大于东界。

若 Reader 接收非空的纯空白过滤文本，在 `StageOptions` 和 `Config` 的 `WhitespaceFilterExtensions` 中列出对应的扩展名。该名称必须已在 `FilterExtensions` 中声明。含换行的值还需要 `MultilineFilterExtensions`。空字符串始终无效。Reader 负责判断表达式是否合法。

若后端偏移量为有符号 32 位整数，设置 `cfg.MaxPageOffset = 2147483647`。引擎会省略偏移量超过上限的分页链接。零值不限制链接偏移量。宿主仍须检查请求中的偏移量。

默认情况下，引擎先将起始位置限制在匹配总数内，再计算上一页。设置 `cfg.PreviousFromStartIndex = true` 后，引擎从请求位置回退一页，最小为零。例如，匹配两条记录时，`STARTINDEX=9&COUNT=1` 返回空页，上一页从 8 开始。

## 分别指定数值输入和输出

将 String 字段的 `Field.FilterType` 设为 Number，可在过滤时使用数值比较，在输出时保留 `"NaN"` 等文本。对 Number 字段启用 `ExactNumberOutput` 后，GML 和类型化 GeoJSON 可以原样输出 `1e400` 等通过预算校验的 JSON 数字。XSD 仍声明 xsd:double。客户端若转为 float64，仍可能损失精度或溢出。

在 FES 端启用 `XMLFilter.PreserveNumberSpelling`，在 Text 编码端启用 `cql2.Options.PreserveNumberSpelling`，可保留 `-1E-400` 等数字的原始写法。前者同时启用精确转换。数值以 `Literal.Number` 为准，编码器会核对原始写法与数值是否匹配，并校验目标语法。启用 `ExplicitLogicalGrouping` 可为嵌套逻辑运算加括号。数据库方言转换仍由宿主负责。

若需保留 `1e1025`、`0e-1025` 或 1,050 位小数，请在绑定与编码时使用相同的单个数字限制。零值分别默认 1,024 字节和指数绝对值 1,024。两项上限分别为 65,536 与 1,000,000,000。WFS 在启用 `ExactNumbers`、`PreserveNumberSpelling` 或 `LexicalNumbers` 时允许自定义限制。请求、过滤表达式和输出属性的预算保持不变。反向比较需要启用 `PropertyComparisons`。

```go
numbers := cql2.NumberLimits{MaxBytes: 2048, MaxExponent: 2048}
cfg.XMLFilter.PreserveNumberSpelling = true
cfg.XMLFilter.NumberLimits = numbers
textOptions := cql2.Options{
	Properties:          map[string]cql2.Type{"exact": cql2.Number},
	PropertyComparisons: true, PreserveNumberSpelling: true,
	NumberLimits: numbers,
}
```

如果宿主仅转发数字文本，可在 `cfg.XMLFilter` 和 `cql2.Options` 上同时设置 `LexicalNumbers = true`。例如，`1e1000000001` 可以从 FES 传到 CQL2 Text。该模式校验数字语法和字节数，保留 `Literal.NumberSpelling`，不展开指数。它不保证后端能计算该数值。需要规范化数值或限制指数时，沿用上面的配置。

此选项只影响 FES 的 Number 字段和 CQL2 Text 的标量数字。它不放宽 FES 整数、几何坐标、CQL2 JSON 输入或字符串类型转换的限制。函数的 Integer 参数仍须通过指数范围和整数校验。

## 声明原始 GeoJSON 属性

启用 `GeoJSON.RawFeatures` 后，只需提供 Reader ID 和原始 Feature。`Collection.RawGeoJSONFields` 为 nil 时沿用集合字段。显式传入的映射替换整套字段声明，默认情况下，空映射不允许任何属性。

```go
cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{
	AllowArrayProperties: true, AllowEmptyPoint: true, AllowMixedDimensions: true,
}
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"tags": {ArrayElementType: cql2.Integer},
	"big":  {Type: cql2.Integer},
}
```

此配置允许 tags 为整数数组，big 为大整数。顶层 Point 的 `coordinates: []` 与 null 几何分别控制。使用上述类型声明时，未声明的属性、嵌套数组和非法要素都会使整页失败。该配置不改变 XSD、GML 或过滤字段。

若整个属性及所有嵌套成员都可公开，可改用 `JSONKind` 限定最外层类型。该规则与同一字段上的 `Type` 和 `ArrayElementType` 互斥。

```go
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"obj":     {JSONKind: wfs.JSONKindObject},
	"matrix":  {JSONKind: wfs.JSONKindArray},
	"exact":   {JSONKind: wfs.JSONKindScalar},
	"special": {JSONKind: wfs.JSONKindScalar},
}
```

以上字段均允许 null。数组允许嵌套，标量可为字符串、布尔值或数字。`1e400` 保持数字原文，`"NaN"` 保持字符串。每个对象的键必须唯一。完整要素的最大深度为 64，根为 0。仍需遵守 `GeoJSON.MaxFeatureBytes` 与 `MaxResponseBytes`。

同一属性在不同记录中可以有不同类型。用 `JSONKindObjectOrArray`、`JSONKindObjectOrScalar` 或 `JSONKindArrayOrScalar` 允许两种类型。仅在所有类型和嵌套内容都可公开时使用 `JSONKindAny`。

显式设置 `RawGeoJSONFields` 后，可以用 `RawGeoJSONExtraField` 批准映射之外的属性。回调可能并发执行。已声明字段始终按原规则校验。返回空值或未知类型会使整页失败。

```go
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"nested": {JSONKind: wfs.JSONKindAny},
}
collection.RawGeoJSONExtraField = func(ctx context.Context, name string) wfs.JSONKind {
	if name == "big" {
		return wfs.JSONKindScalar
	}
	return ""
}
```
