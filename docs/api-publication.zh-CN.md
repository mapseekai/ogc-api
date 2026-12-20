# 发布集合与 OpenAPI 文档

[English](api-publication.md) · 简体中文 · [文档](README.zh-CN.md)

## 编码已授权的目录

调用 `api.EncodeCollection` 编码单个集合，或把已授权的页和对应的 `api.CollectionQuery` 交给 `api.EncodeCollectionPage`。两个函数都返回 JSON 字节。将 `BaseURL` 设为当前分组可信的公开 API 前缀。集合 ID 使用已解码的值，可包含字面斜杠。输入元数据只保留可公开的链接。

```go
next := uint64(1)
body, err := api.EncodeCollectionPage(
	api.CollectionPage{NextOffset: &next},
	api.CollectionQuery{Limit: 100},
	api.CollectionDocumentOptions{
		BaseURL:           "https://maps.example.org/groups/east/ogc",
		PreserveEmptyText: true,
		OmitLinks:         []string{"parent"},
	},
)
```

第一页包含 `"collections":[]`，以及带 `offset=1` 的 `next` 链接。要发布可见集合总数，将 `NumberMatched` 设为指针，指向零也会输出。用 `OmitNumberMatched` 和 `OmitNumberReturned` 分别省略两项计数。

编码器构造 `self` 和 `parent`，并为 `ItemType: "feature"` 的集合构造 `items`。输入中的这三种关系会被替换。用 `OmitLinks` 可在整个响应中省略指定的关系。`PreserveEmptyText` 输出空标题和空描述。要省略有值或无值的字段，分别使用 `OmitTitle` 或 `OmitDescription`。`PageFormat` 在分页链接中写入显式的 JSON `f` 值。

## 发布动态 ID 的 OpenAPI 文档

调用 `api.EncodeOpenAPI`，声明宿主在公开 `BaseURL` 下提供的操作。用 OpenAPI Schema 表达路径和查询参数的约束。内置 Schema 包括 `LandingPage`、`Collection`、`Collections`、`FeatureCollection`、`Feature` 和 `Problem`。在 `Schemas` 中声明额外的 Schema，并通过本地 JSON Pointer 引用。路径中的每个占位符都要声明对应的路径参数。

```go
definition, err := api.EncodeOpenAPI(api.OpenAPIDeclaration{
	BaseURL: "https://maps.example.org/groups/east/ogc",
	Title:   "Authorized features",
	Operations: []api.OpenAPIOperation{{
		Path:   "/collections/{collectionId}/items",
		Method: "GET",
		ID:     "items",
		Parameters: []api.OpenAPIParameter{
			{Name: "collectionId", In: "path", Schema: api.OpenAPISchema{"type": "string", "format": "uuid"}},
			{Name: "limit", In: "query", Schema: api.OpenAPISchema{"type": "integer", "minimum": 1, "maximum": 200}},
		},
		Responses: map[string]api.OpenAPIResponse{
			"200": {
				Description: "Successful response",
				Content: map[string]api.OpenAPISchema{
					common.GeoJSON: {"$ref": "#/components/schemas/FeatureCollection"},
				},
			},
		},
	}},
})
```

在 `Parameters` 中声明过滤与分页参数，在 `Responses` 中声明宿主返回的状态码。用 `Deprecated` 标记旧操作。对于有 200 响应的 GET 或 HEAD，启用 `ConditionalRead` 可生成 `If-None-Match`、`ETag` 和 304。用 `MaxDocumentBytes` 限制 JSON 输出。运行时的路由绑定和访问授权仍由宿主负责。

在 `SecuritySchemes` 中声明 HTTP 或 API 密钥鉴权。`[]api.OpenAPISecurityRequirement{{"apiKey"}, {"basicAuth"}}` 表示任选一种方案。宿主要求同时满足多个方案时，将方案名放在同一个要求中。操作的 `Security` 为非 nil 空切片时，清除继承的鉴权要求。 [OpenAPI 3.0.3 鉴权要求](https://spec.openapis.org/oas/v3.0.3#security-requirement-object)

## 向引擎传入已解码的查询

如果传输层已解码查询，将 `Input.DecodedQuery` 设为指向 `url.Values` 的指针，并将 `RawQuery` 留空。解码前限制原始查询字节数。保留参数的每次出现，并在 `Handle` 期间保持映射和切片稳定。引擎按出现次数计数，并计算每次出现的参数名和值的解码字节数。参数名区分大小写。每个参数必须有一个值，显式空字符串也计作一个值。引擎对两种入口执行相同的格式协商、分页和过滤规则。
