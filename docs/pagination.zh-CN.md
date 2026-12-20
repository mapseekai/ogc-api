# 为要素与目录配置分页

[English](pagination.md) · 简体中文 · [文档目录](README.zh-CN.md)

本指南说明如何为 Features、集合目录、处理过程和作业列表启用分页。客户端持续跟随响应中 `rel="next"` 的链接，直到该链接不再出现。满页仍可能是最后一页，空集合目录页也可能仍包含 `next` 链接。

| 路由 | 启用方式 | 位置参数 | 超过最大 `limit` 时的行为 |
| --- | --- | --- | --- |
| `/collections/{id}/items` | Reader 返回游标，或设置 `features.Options.OffsetPagination` | 不透明游标或公开偏移量 | 截断至最大值 |
| `/collections` | 设置 `Catalog.CollectionPaging` | 公开偏移量 | 默认拒绝，启用 `ClampLimit` 后截断 |
| `/processes` | 超过 10 个过程时自动启用，或传显式分页参数 | 数字游标 | 拒绝 |
| `/jobs` | 注册 `JobLister` | 不透明游标 | 拒绝 |

默认每页 10 条，最大 1,000 条。集合目录和 Features 服务可以覆盖默认值。`limit` 必须是正整数。这些扩展不会添加新的 OGC 符合性类或数据库分页引擎，实际读取、授权与排序由 `Reader` 或 Provider 执行。

## 回放作业列表

注册 `JobLister` 后可启用 `/jobs` 分页。沿 `self` 使用当前游标和生效的 `limit` 读取同一页，沿 `next` 前进。例如每页 1 条时，若 `JobLister` 返回游标 `a+b%,`，下一页地址以 `/jobs?cursor=a%2Bb%25%2C&limit=1` 结尾。原样访问该链接即可，后端收到的游标仍为 `a+b%,`。翻页时请保持授权范围和排序稳定。

## 设置查询上限

请在 `api.Limits.MaxParameters` 和 `api.Limits.MaxQueryBytes` 中为最长的 `self`、`next` 或 `prev` 链接留出空间。字节数按 URL 编码后的查询串计算。例如集合请求 `f=json&limit=1` 在链接中加入 `offset` 后需要 3 个参数。如果生成的链接超过任一限制，引擎会返回 500，并在 `Plan.ProtocolError` 中记录诊断信息。请调高相应上限或缩短后端游标，重试时保留所有筛选条件。

## 读取要素分页

在默认游标模式（`Query.Offset == nil`）下，游标归 `Reader` 所有。存在下一页时，将游标原样填入 `Page.NextCursor`。请保持排序稳定，例如按时间戳排序并用要素 ID 打破平局。

要启用偏移量分页，请在目标集合上设置 `features.Options.OffsetPagination = true`，并请求 `items?offset=0&limit=20`。显式传入 `0` 会选择偏移量模式的第一页。URL 中的 `offset` 必须是非空十进制 `uint64`（0 到 `18446744073709551615`）。负数、正负号、小数、溢出和重复参数返回 400。`offset` 与任何 `cursor` 参数（包括空 `cursor`）互斥。在未开启选项的集合或单要素路由上传入 `offset` 会返回 400。

1. 先执行授权，再联合求值 `BBox`、`Datetime`、`Properties` 和 `Filter`。
2. 跳过 `*Query.Offset` 个匹配要素，最多返回 `Query.Limit` 个。
3. 仅当确实还有后续数据时设置 `Page.NextOffset`。该值必须大于本次偏移量，且小于已知的 `NumberMatched`。末页保持 `NextOffset` 为 nil，即使该页刚好满页。
4. 另一个续页字段必须留空。返回后将 Iterator 和元数据指针所有权移交引擎，并在所有退出路径调用 `Plan.Finish`。

引擎在后续链接中保留 `bbox`、`datetime`、普通属性、`filter`、`filter-lang`、`filter-crs`、`bbox-crs`、`crs`、`f` 和 `limit`。`prev` 位置为 `max(0, offset - limit)`。数据集变化可能导致跨请求结果偏移。Features 的正整数 `limit` 超过 `MaxLimit` 时仍会截断，包括超过 `uint64` 的正十进制文本。

`offset` 是 `FilterProperties` 的保留名称。请重命名原有使用该名称的旧属性过滤配置。CQL2 queryables 仍可在显式过滤表达式中使用 `offset`。

## 分页读取集合目录

在构建快照前设置 `catalog.CollectionPaging = &api.CollectionPaging{DefaultLimit: 25, MaxLimit: 100}`。两个零值分别选择 10 和 1,000，`DefaultLimit > MaxLimit` 会在发布时被拒绝。请求 `/collections?limit=25&offset=0`。该路由仅接受 `f`、`limit` 和 `offset`。未配置 Provider 时，引擎切分已排序的静态目录，超出末尾时返回空数组 `[]`。

对于描述体较大的目录，请实现 [CollectionMetadataProvider](../api/collections.go)。

- `Collections(ctx, scope, query)` 一次读取一个有界的可见页。
- `Collection(ctx, scope, id)` 为 `/collections/{id}` 读取单个描述，避免全量扫描目录。

默认情况下，请在同一个已授权快照中注册所有允许的 ID 和能力绑定。Provider 负责填充元数据，不能发布新路由或绕过授权。位于其他页的已注册 ID 仍可直接访问，未注册 ID 会在调用 `Collection` 前返回 404。返回未注册、重复或错误 ID 会被拒绝。要变更可用 ID 或权限视图，请通过 `AtomicCatalog` 发布新快照，并等待在途请求结束后再回收旧 Provider。

引擎按文档预算校验并复制返回的元数据，并基于快照生成能力链接。Provider 只能补充非路由的公共链接。若权限过滤隐藏了整页数据，且扫描尚未结束，请返回递增的 `NextOffset`。`PreviousOffset` 必须向后移动。`NumberMatched` 只能统计可见集合，未知时省略。无效的 Provider 元数据（例如非法 extent）会返回 500 并保留私有 `Cause`，不会误报为客户端 400 错误。

## 按需解析集合能力

同时设置 `Catalog.ResolveCollection` 和 `CollectionPaging.Provider`。目录提供当前页可见的 ID 和续页位置。解析函数按可信 scope 和 ID 返回元数据与能力绑定。直接访问单个集合时只调用一次解析函数，跳过列表和 Provider 的 `Collection` 方法。不可见的 ID 应返回 `common.ErrNotFound`。引擎按公开地址重建链接，并在每次请求判断 ETag 前先解析权限。

嵌套分组使用包含完整公开前缀的 `Catalog.BaseURL`，例如 `https://example.org/gis/groups/north/roads`。调用 `api.EncodeDiscovery` 时只传当前已授权的集合绑定。该函数直接生成入口、符合性文档和 OpenAPI，不调用解析函数。权限变化后需重新生成文档。要保留空标题和描述，请启用 `Catalog.PreserveEmptyText`。

## 分页读取过程目录

请求 `/processes?limit=1` 并沿返回的游标翻页。若有 12 个过程，首个 `next` 链接以 `?cursor=1&limit=1` 结尾。游标等于总数时返回空页，大于总数或参数为空时返回 400。未发布过程时该路由返回 404。

## 处理缓存与兼容性

分页元数据和惰性集合描述均使用 `Cache-Control: private, no-cache`，不沿用公开静态缓存策略。ETag 包含可信 scope、路径、已接受参数和表示字节。引擎先选定已授权快照并调用 Provider，再判断 `If-None-Match`，防止撤权后仍通过旧 ETag 获得 304。百分号编码的路径别名同样走分页、授权和惰性读取逻辑。

Reader 和 HTTP handler 签名保持不变，`Options`、`Query`、`Page` 和 `Catalog` 新增字段均为可选。外部使用无字段名结构体字面量时须改为具名字段。OpenAPI 仅在相应功能启用时发布分页参数。游标只表示当前排序下的位置，不固定数据库快照。

## 验证分页行为

- `features/query_test.go` 验证精确整数解析、显式开启及游标与偏移量互斥。
- `api/features_test.go` 验证显式续页与迭代器清理。
- `test/citefeatures/main_test.go` 验证全部谓词后应用偏移量，覆盖首、中、满尾、空页、最大 `uint64` 以及过滤与 CRS 链接保留。
- `api/collections_test.go` 验证静态与惰性页、空权限页、页外路由、304 撤权和原子替换。
- `api/catalog_test.go` 和 `api/openapi_test.go` 验证配置所有权与发现文档发布。

## 下一步

- 阅读 [条件读取与空结果接入](conditional-responses.zh-CN.md)，了解私有验证器与 `BeforeResponse` 复核规则。
- 阅读 [使用 CQL2 过滤要素](features-filtering.zh-CN.md)，将过滤表达式与分页配合使用。
- 阅读 [并发、资源预算与实现替换](high-concurrency.zh-CN.md)，了解查询与编码预算配置。
