# 高并发部署与资源预算

[English](high-concurrency.md) · 简体中文 · [文档目录](README.zh-CN.md)

本指南说明如何为 `api.Engine` 和 `server.Engine` 配置并发准入、内存预算、取消传播和在线快照替换。请根据后端数据库连接池与在途流的内存开销选择合适的上限。

## 配置并发准入上限

通过 `api.Config.MaxConcurrent` 或 `server.Config.MaxConcurrent` 设置最大在途响应数。零值选择 1,024。准入通过原子计数控制，不建立等待队列，也不为等待者创建 goroutine。达到上限时，新请求立即返回 503 和 `Retry-After: 1`。

配额覆盖目录读取、业务处理和响应传输，直到 `Plan.Finish` 才释放。因此慢客户端在 Handler 返回后仍占用配额。`MaxConcurrent` 不限制 QPS、已建立的 TCP 连接数或请求体接收，宿主仍须单独配置读写超时、连接数上限、请求头限制、入口限流和身份授权。

## 检查默认资源限额

| 资源 | 默认上限 | 生效阶段 |
| --- | ---: | --- |
| 原始 Query | 64 KiB | 分配参数 map 之前 |
| 转义后的 URL Path | 16 KiB | 路由之前 |
| Query 参数数量 | 128 | 解码之前 |
| 参与协议处理的请求头 | 16 KiB | 参数与目录处理之前 |
| 执行请求 JSON Body | 1 MiB | 读取与解析执行文档时 |
| 单个编码后 Feature | 1 MiB | 单要素编码时 |
| JSON 结果文档 | 8 MiB | 有界结果汇总时 |
| 单个快照预编码发现文档总量 | 64 MiB | 快照构造时 |

[WMS 和 WMTS 默认限额](compatibility.zh-CN.md#参数和资源限额) 有所不同。这些预算限制单个请求、要素或快照的量级，不是进程总 RSS 或 Go 堆峰值上限。编码预算在主分配前计入要素 ID、链接、JSON 转义和 base64 展开。原始 JSON 的空白字符也计入输入预算。请为渲染图像、数据库游标、HTTP 缓冲和排空中的旧快照预留额外内存。

## 保持流式响应可取消

Features 按 `Iterator.Next(ctx)` 逐要素拉取并校验请求 `Limit` 与输出计数。流中途失败时立即中止传输，不补造截断后的成功文档。瓦片、覆盖数据、地图和单个原始处理结果使用 `response.Payload`。多输出处理使用 `io.MultiReader` 串联各输出，不使用 `io.Pipe` 或后台 goroutine。

请在后端 I/O 和迭代器读取中使用传入的 Context。零值引擎超时会继承调用方截止时间。引擎超时覆盖目录读取、外部调用和正常响应读取，Context 在 `Plan.Finish` 后取消，而非 `Handle` 返回时取消。超时无法强行打断忽略取消的驱动，请提前返回时关闭上游资源。

将真实发送错误传入 `Finish`。`BytesRead` 表示读取并交付传输层的字节数，不代表客户端已确认。不要在完成回调中重入自己的 `Plan.Finish`。修改 `OnFinish`、回调 panic 或外部 `Close` panic 均不会跳过内部取消和准入回收。

API Observer 的 `reject` 记录准入拒绝，`start`、`business`、`handoff` 和 `finish` 记录已接纳请求。Observer 回调同步执行，请保持简短、非阻塞且并发安全，并分别记录协议失败与传输错误。

## 在负载下替换 Provider

`api.NewSnapshot` 在发布阶段完成元数据复制、目录校验、矩阵索引、发现文档编码和 ETag 计算。读请求只读取一次不可变快照指针，不复制整个目录或扫描全部图层。

使用 `api.AtomicCatalog` 原子切换资源式 API 快照。需要同时切换两个引擎时，请参考 [组合 HTTP 示例](../examples/ogcapi/) 中的 `publication` 实现。等待旧代排空通道关闭后，再关闭旧代独占 Provider；共享 Provider 需由独立所有者管理。对于 Fiber 延迟流，Handler 返回可能早于传输完成，应以 `Plan.Finish` 为排空信号。

## 测量真实负载

仓库保留三类互不混淆的验证证据：

1. **准入压力测试。** 2,000 个调用方同时持有响应。配额 2,048 时全部接纳；配额 64 时仅接纳 64 个，其余立即拒绝直至响应结束。
2. **本机 TCP 契约测试。** 64 个有界 HTTP/1.1 客户端发送 2,000 次固定内存瓦片请求，校验状态码、字节内容、读取和关闭。
3. **微基准。** 对元数据、瓦片请求及 100 要素流式编码测量墙钟时间、`B/op` 和 `allocs/op`。

```bash
go test -race -count=5 -run 'TestTwoThousand|TestAtomic|TestInFlight|TestScoped|TestObserver' ./api
go test -race -count=5 -run 'TestAdmission|TestClosePanic' ./server
go test -count=1 -run '^TestPooledHTTPConcurrency$' -v ./examples/ogcapi
go test -run '^$' -bench 'Benchmark(MetadataParallel|TileParallel|CollectionStream)$' \
  -benchmem -cpu=1,4,8 -count=3 -benchtime=300ms ./api ./features
```

`RunParallel` 报告的是总墙钟时间除以操作数，不是单请求 P95。请针对真实数据源单独测量尾延迟。历史测量结果见 [升级验证记录](upgrade-test-report.zh-CN.md)。

## 下一步

- 阅读 [Web 框架接入指南](adapter-guide.zh-CN.md)，配置 `Plan.Finish`、超时和 Fiber 延迟流。
- 阅读 [处理条件读取与空结果](conditional-responses.zh-CN.md)，通过 304 和 204 减少不必要的正文读取。
- 阅读 [协议能力](compatibility.zh-CN.md#参数和资源限额)，核对 WMS 和 WMTS 默认限额。
