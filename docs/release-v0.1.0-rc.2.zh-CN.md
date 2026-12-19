# v0.1.0-rc.2 核心库技术预览

[English](release-v0.1.0-rc.2.md) · 简体中文 · [文档目录](README.zh-CN.md)

**候选版本正在准备，尚未发布标签。** 当前可安装的预览版是 [v0.1.0-rc.1](release-v0.1.0-rc.1.zh-CN.md)。可用本分支源码试用下列改动。核心模块需要 Go 1.24.0 或更高版本，工作区、Gin 和 Fiber 示例需要 Go 1.25.0 或更高版本。

## 从 rc.1 升级

标签发布后，在已有 Go 模块中执行以下命令。

```bash
GOWORK=off go get github.com/mapseekai/ogc-api@v0.1.0-rc.2
GOWORK=off go mod verify
GOWORK=off go test -mod=readonly ./...
```

沿用已有导入路径和后端接口即可。可以运行[入口页示例](../README.md#add-the-library-to-a-go-module)，预期输出为 `200 Roads`。如果应用会缓存响应、构造 URL 或生成客户端，请重点核对以下行为。

| 涉及范围 | 升级注意事项 |
| --- | --- |
| 地图路由 | `/collections/roads/map/extra` 等多余路径返回 404，不调用渲染器。合法路径使用不支持的方法仍返回 405。 |
| 过程分页 | 直接访问返回的 `next` 链接。显式传入的 `f` 会保留在 `self` 和 `next` 中。空的 `cursor` 或 `limit` 返回 400。每次发布快照仅排序一次过程 ID。 |
| 缓存 | 过程分页响应使用 `private, no-cache`。请用同一作用域和页面的 ETag 重新验证。等价编码路径共享验证器。未请求分页的小目录保留配置的元数据缓存策略。 |
| OpenAPI | GET 操作声明 `If-None-Match`、ETag 和 304。304 没有正文，跳过解码后仍需调用 `Plan.Finish`。 |
| 要素超限 | 用 `errors.Is(err, features.ErrFeatureTooLarge)` 判断单要素编码是否超限。单条请求返回通用 500。流式传输已经开始时，停止发送并将错误传给 `Finish`。 |

可参考 [Reader 测试示例](../providertest/features_test.go)，用固定数据和 `providertest.CheckFeatures` 核对分页、单条查询、取消和关闭行为。仅在测试代码中导入该包。

## 验证分页

在至少发布两个过程的服务上，请求第一页并显式指定格式。

```http
GET /ogc/processes?f=json&limit=1 HTTP/1.1
Host: example.org
Accept: text/html
```

响应中的 `next` 链接以 `/ogc/processes?cursor=1&f=json&limit=1` 结尾。沿用原请求头访问它，第二个过程仍以 JSON 返回。若自定义查询限制，请允许三个参数，并为转义后的格式和最长游标留出足够字节。服务端无法生成可访问的分页链接时会返回 500。

## 范围和验证

预览范围见[协议支持表](compatibility.zh-CN.md)。本次不包含 Features 写入、WFS 和 WCS。宿主负责存储、授权、重投影与作业持久化。

[WMTS 历史结果](cite-results-2026-10-15.zh-CN.md)仍有两个 I/J 越界用例直接失败。[Features 历史对照](release-v0.1.0-rc.1.zh-CN.md)分列官方失败和本地修订结果。Maps 和 Coverages 使用开发套件。这些记录早于 rc.2，本次未取得新的认证。

模块附带 62 个离线测试资源。再分发源码时请保留[第三方声明和许可原文](../THIRD_PARTY_NOTICES.md)。

打标签前，运行 `./scripts/check.sh --consumers` 和 `make apidiff`，以 rc.1 为兼容性基线，记录最终提交及对应 CI 结果。标签发布后，在全新模块中验证安装，同步更新独立示例和工作区，再更新 API 比较基线。另见[正式发布条件](release-readiness-2026-10-15.zh-CN.md#正式发布前仍需完成)。
