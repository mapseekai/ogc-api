# 运行 OGC 符合性测试

[English](cite.md) · 简体中文 · [文档目录](README.zh-CN.md)

解读历史结果前，请先阅读[Go 模块发布标准](release-policy.zh-CN.md)和[已知问题](../KNOWN_ISSUES.zh-CN.md)。认证结论针对具体部署的服务，涵盖其适配层、后端和数据。

请使用具有固定公网地址和测试数据的独立部署，并确保 [OGC CITE 平台](https://cite.opengeospatial.org/)可以访问。每次运行都要记录产品提交、套件版本、运行环境、数据版本、启用的符合性类别和原始报告。

引用历史批次时请注意以下边界：

- 2026-10-14 至 15 的[官方结果记录](cite-results-2026-10-15.zh-CN.md)早于 v0.1.0，基于 `8a8ff6146747b928a93accab61d1c2c3c250f6ee` 加当时本地改动。WMTS ETS 1.11 的 2 个直接失败、13 个跳过、3 个继承失败和 9 个 `CONTINUE` 均保留。Maps 和 Coverages 结果来自开发套件，不是正式认证套件。
- 后续 Features Part 1 与 Part 2 运行须区分官方 ETS 1.9（`e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`）、官方普通 classpath 或 TEAM Engine 运行、PR 候选与非官方本地修订。本地修正版通过不能抵消官方失败。`1.9-local-crs3d-integrated-r6` 不是官方发行版。
- Features Part 3（CQL2）属于受限解析与发现 profile。现有 Features ETS 1.9 结果不构成 Part 3 验证。

## 检查服务发现

将 `WMSURL`、`WMTSURL` 和 `RESTBaseURL` 设为测试执行器可访问的地址。本地服务监听 18080 端口时，抓取并校验两份能力文档。

```bash
curl --fail \
  'http://127.0.0.1:18080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities' \
  -o /tmp/ogc-wms-capabilities.xml

curl --fail \
  'http://127.0.0.1:18080/wmts?SERVICE=WMTS&REQUEST=GetCapabilities' \
  -o /tmp/ogc-wmts-capabilities.xml

xmllint --nonet --noout /tmp/ogc-wms-capabilities.xml
xmllint --nonet --noout /tmp/ogc-wmts-capabilities.xml
```

核对图层名、格式、维度、坐标系、网格标识和 REST 模板是否与宣告操作一致。运行套件前先各请求一张瓦片和一幅地图。也可以先执行 `./scripts/check.sh --consumers` 验证仓库夹具。

## 准备并启动测试宿主

[CITE 示例](../examples/cite/)需要外部夹具。再分发任何夹具前请查阅[第三方声明](../THIRD_PARTY_NOTICES.md)。

1. 检出 [ets-wms13](https://github.com/opengeospatial/ets-wms13) 的 `9a45b91e8e1dc600f574002ac89342b20bac3106` 提交。将 `src/site/resources/png-worldfiles-wms-1.3.0.zip` 中的 PNG 和 PGW 文件解压到 `data/`。
2. 在仓库根目录使用 GDAL 转换 Blue Lake 的六个 Shapefile（`BasicPolygons`、`Buildings`、`Forests`、`Lakes`、`NamedPlaces` 和 `Ponds`），假设 `ets-wms13/` 检出在同级目录。
3. 从 [ets-wmts10](https://github.com/opengeospatial/ets-wmts10) 的 `b259ee6eb551b171597a33d901cf6d45d156931e` 提交复制 `src/main/resources/nodataSquare.png` 到 `data/`，保持文件名大小写不变。

```bash
ogr2ogr -f GeoJSON data/Lakes.json \
  ets-wms13/src/main/resources/data/shapefile/Lakes.shp -t_srs OGC:CRS84
```

在隔离测试网络中启动宿主并绑定所有网卡。如果容器执行器使用不同的网关主机名，请替换 `OGC_PUBLIC_URL`。

```bash
OGC_CITE_DATA="$PWD/data" \
OGC_ADDR=0.0.0.0:18088 \
OGC_PUBLIC_URL=http://host.docker.internal:18088 \
go run ./examples/cite
```

| 路由 | 测试数据或操作 |
| --- | --- |
| `/wms`、`/wms11` | WMS 1.3.0 与 1.1.1 |
| `/wmts`、`/wmts/1.0.0/WMTSCapabilities.xml` | WMTS KVP 与 REST 发现 |
| `/tiles/`、`/info/`、`/samples/`、`/sampleinfo/` | REST 瓦片、示例图层与要素查询 |
| `/tilesapi/` | 覆盖赤道、极区和日期线两侧的七个合成点及 `WebMercatorQuad` 瓦片 |
| `/processapi/` | 回显处理过程，提供 JSON `message` 与纯文本 `copy` 输出、有界内存作业（`pause` 0 至 5 秒）以及宿主本地 `/processapi/input` 引用 |

WMS 1.3.0 使用 `basic=basic&queryable=queryable`，WMS 1.1.1 REST 包装器使用 `profile=queryable`。WMTS 请核对 `TransparentNodata` 图层、`Default_style` 样式、矩阵 `0`、行 0 和列 0。Maps 和 Coverages 使用组合示例 `/ogc`。Maps 开发套件须传入正数 `noofcollections` 上限（例如 `100000`），其部分实现不会把 `-1` 解释为全部集合。

## 执行完整 WMTS REST 与要素查询测试

官方 ETS 1.11 的自动表单 `wmts-auto.xml` 固定关闭 REST 和 `GetFeatureInfo`。完整测试需使用官方 TEAM Engine 6.0.0-RC2 控制台，并提供两份 XML 表单。

```bash
TE_BASE=/root/te_base sh test.sh \
  -source=/root/te_base/scripts/wmts/1.0.0/ctl \
  -suite=wmts:server.suite.base \
  -form=/root/wmts-full-form.xml \
  -form=/root/wmts-full-all-tests-form.xml
```

第一份 `<values>` 表单填写 `capabilities-url`，并开启 `fail-early`、`include-CommonOperations-tests`、`include-GetCapabilities-tests`、`include-GetTile-tests`、`include-GetFeatureInfo-tests`、`include-kvp-get-encoding` 和 `include-restful-encoding`。第二份表单将 `wmtsFunctions.xml` 中声明的 `whichServer...tests` 或 `Tests` 选择字段设为 `all`。

运行 `viewlog.sh -session=<会话标识> -html` 生成 EARL 和 HTML 报告，并保留完整原始分片日志。由于导出器可能遗漏 `CONTINUE`，判定应以原始日志为准。分别记录直接失败、继承失败、跳过和未决项。详见[10 月 15 日测试记录](cite-results-2026-10-15.zh-CN.md)。

## Features Part1/Part2与本地整合验证

运行官方 1.9 JAR（`e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`）时使用[多坐标系验证命令](features-crs.zh-CN.md#验证坐标系处理)，并将 classpath 与 AIO 结果分开保存。`test/citefeatures` 在根 API 提供 2D 集合，在 `/three-dimensional/` 提供真实高度数据，两套须完整报告，不得删数据换绿。`test/citefeatures/run_ets.py` 仅接受固定 SHA-256 的官方原版 1.9 AIO。

复现历史本地对照需要独立的 ETS 仓库（`1.9-local-crs3d-integrated-r6`，ETS 提交 `721215892cc587c87b32c58e69f2f7b735d5af29`，产品提交 `2ca754a0d0f66160a0d080b9c557237f2de593be`）、匹配的 `integration-lock.json`、两份 JAR 和空输出目录。在产品仓库根目录执行以下命令。

```sh
GO_BINARY=/path/to/go/bin/go python3 "$LOCAL_ETS_ROOT/local-verification/run_all.py" \
  --product-root "$PWD" --lock "$INTEGRATION_LOCK" \
  --local-jar "$LOCAL_ETS_JAR" --official-jar "$OFFICIAL_ETS_JAR" \
  --output "$NEW_RESULT_DIRECTORY"
```

入口会先校验 HEAD、工作区是否干净和工件哈希，再从冻结产品构建夹具并在动态回环端口上运行两套测试。传 `--validate-only` 仅检查来源。任何原官方失败都会使入口非零退出，即使本地修正版通过。详见[候选说明的后续 Features 记录](release-v0.1.0-rc.1.zh-CN.md#2026-10-3031-features-历史对照)。

## 记录结果与定位职责

| 记录项 | 内容 |
| --- | --- |
| 套件 | 名称、发行版或提交、测试选项 |
| 服务 | 源码提交、可访问地址与宿主配置 |
| 数据 | 数据集版本、图层、样式、矩阵与维度 |
| 执行 | 时间、会话标识与执行器环境 |
| 结果 | 各测试项原始状态、断言与报告 |

协议解析、目录与 XML 问题归入核心包。图像尺寸、地理范围、样式与像素内容问题归入后端 Provider。网络访问与响应写出问题归入宿主适配层。
