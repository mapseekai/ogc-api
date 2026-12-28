# v0.2.7 已知问题

[English](KNOWN_ISSUES.md) · 简体中文 · [发行说明](docs/release-v0.2.7.zh-CN.md)

请按[协议支持表](docs/compatibility.zh-CN.md)选择操作。下列套件计数来自历史运行。本次发布检查覆盖 Go 库与示例，未对具体部署进行 OGC 认证。

## 从 v0.2.0 迁移过程作业

以下三项代码缺陷已在 v0.2.1 修复。本节仅适用于仍在运行 v0.2.0 或需要修复 v0.2.0 写入的历史作业记录的场景。

撤销作业时请发送 `Accept: application/json`。即使客户端排除了普通 JSON，v0.2.0 服务端也可能已经撤销作业。重试前请先查询状态。在 64 位系统上，建议保留 8 MiB 默认文档上限或按业务需要设置小于 `math.MaxInt` 的上限，以免流内容变成空值。

若使用 `encoding/json` 保存 `processes.Execute`，v0.2.0 会丢弃显式的 `"outputs":{}`。当客户端不选择任何输出时，请另存原请求。更新存储逻辑前请参阅 [v0.2.1 已修复的问题与迁移步骤](docs/release-v0.2.1.zh-CN.md)。

## WMTS 瓦片范围的表达限制

如果一组限制允许访问矩阵集中的全部瓦片，能力文档会省略这组限制。对于受限范围，WMTS 1.0 的 XML 模式要求最大行号和最大列号均为正数。如果任一上限为零，编码 `Contents` 会失败。请在上线前用实际目录生成能力文档，保留原有访问范围。瓦片请求仍按目录中的精确范围校验。

## WFS 与 WCS 互操作

GDAL 样例覆盖 WFS 分页读取和 GeoTIFF 往返。接入时请用实际客户端核对字段名映射、要素 ID 和坐标维度。WCS 还需用自己的栅格读取器核对原生网格、像元对齐和无数据值。这两个协议的支持范围暂无官方 ETS 结果。

## WMTS 要素信息查询

KVP `GetFeatureInfo` 的像素坐标越界时，服务返回 HTTP 400、`PointIJOutOfRange` 和对应的 `I` 或 `J` 参数名。WMTS 1.0（07-057r7 表 26 和 A.3.6.4）区分像素越界和瓦片越界。ETS 1.11 在这两个像素用例中期望 `TileOutOfRange`。

对于 256×256 的瓦片，两个像素下标都应在 0 至 255 之间。其他网格请按矩阵实际宽高计算。请在客户端分别处理像素和瓦片越界。可在源码目录执行以下命令验证边界行为。

```sh
go test -count=1 ./server -run '^TestWMTSFeatureInfoPixelBounds$' -v
```

[10 月 15 日的报告](docs/cite-results-2026-10-15.zh-CN.md)记录了 91 个通过、2 个直接失败、13 个跳过，另有 3 个继承失败和 9 个 CONTINUE。对应的 REST 用例通过。截至 2026 年 12 月 19 日，[上游问题 #99](https://github.com/opengeospatial/ets-wmts10/issues/99) 和[修复提案 #100](https://github.com/opengeospatial/ets-wmts10/pull/100) 仍开放。待上游修正后，应复测两个 KVP 断言再关闭此项。

## Features 与坐标系

Features 1.9 官方套件对 Part 1 和 Part 2 的测试结果受打包方式影响。下表依次列出通过、失败、跳过的数量。

| 运行方式 | 二维 | 三维 |
| --- | --- | --- |
| TEAM Engine classpath | 249 / 0 / 5 | 87 / 3 / 10 |
| 官方一体化 JAR | 248 / 1 / 5 | 85 / 5 / 10 |

classpath 方式避开了资源打包冲突。六值范围和三维数值断言仍待复核。[本地修订套件对照](docs/release-v0.1.0-rc.1.zh-CN.md#2026-10-3031-features-历史对照)保留了原版失败记录。Part 3 暂无官方通过记录。

启用其他坐标系前，请用部署环境中的已知数据验证轴顺序、查询范围、变换后的坐标和 `Content-Crs`。至少选一个能命中要素的范围。Reader 负责坐标转换和过滤求值。参见[坐标系配置](docs/features-crs.zh-CN.md)与 [CQL2 支持范围](docs/features-filtering.zh-CN.md)。复验时请记录运行器版本和测试数据。

## 其他验证范围

Maps 和 Coverages 使用过开发版套件。覆盖数据读取支持 19-087 / 1.0.0rc4 草案的部分能力。请用实际后端核对图像内容、网格对齐和返回值。示例使用合成数据。独立的 Gin、Fiber 和 net/http 示例返回固定图片。需要按请求尺寸生成地图时，请运行[组合示例](README.zh-CN.md#运行示例服务)。

[历史报告](docs/cite-results-2026-10-15.zh-CN.md)也记录了跳过项和早期 WMS 推荐元数据问题，应与必测组结果分开解读。部署测试见 [CITE 指南](docs/cite.zh-CN.md)。
