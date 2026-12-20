# WFS 过滤引用映射与 GeoJSON 输出

[English](wfs-options.md) · 简体中文 · [文档](README.zh-CN.md)

## 映射公开的 FES 引用

通过 [`Config.XMLFilter`](../wfs/filter.go) 的回调配置公开引用。XML POST 与内嵌 FES `FILTER` 的 GET 请求共用这些回调。回调为 nil 时，采用内置的字段名或 ID 映射。

回调接收 `XMLReference`，其中包含原始集合 ID、XML 解码后的引用、去除外部空白的本地名和命名空间 URI。最内层的 XML 前缀声明优先于 GET 的 `NAMESPACES` 绑定。没有前缀时，命名空间 URI 为空。`ResourceId` 包含冒号时，第一个冒号前的内容是前缀。

`ValueReference` 返回已声明字段的原始名称。引擎按字段类型校验比较值。`ResourceID` 返回所选集合的原始 ID 和要素的稳定 ID。引擎校验两个 ID，按首次出现顺序去重。对于独立的 KVP `RESOURCEID` 参数，传入 WFS 生成的要素 ID。

应用命名空间内已声明的字段名，以及有效的 WFS 要素 ID，必须保留原有含义。未绑定的前缀、别名冲突、无效映射结果和回调错误都会使引擎返回定位到 `FILTER` 的 `InvalidParameterValue` 异常。回调的错误信息保留在服务端。回调可能被并发调用，并接收请求的 context。宿主负责选择已授权的目录和 Reader。

## 保留 Reader 返回的 GeoJSON

开启 [`Config.GeoJSON.PreserveFeatures`](../wfs/feature.go)，并为每项结果设置完整的 `Feature.GeoJSON`。同时填写原有的 ID、几何和属性字段。Reader 将原始字节的所有权随页转交给引擎。扩展字段应只包含可公开的值。

原始 Feature 的 `id` 必须是字符串或数字，并与 Reader 的 ID 一致。数字 ID 的写法须与 Reader 字符串 ID 一致。几何和属性也必须与 Reader 返回的值相同。对象键的顺序可以不同。引擎按原始拼写比较数字，按解码后的内容比较字符串。Reader 未提供属性时，`properties` 可以为 null。`bbox` 的坐标维度必须与集合一致。

编码器保留原始 ID 的类型、数字的写法和公开的扩展字段，并压缩空白、转义 JSON 字符串。引擎校验整页后再返回响应，发现无效要素时返回异常。`GeoJSON.MaxFeatureBytes` 限制每个保留要素的字节数，计入输入空白和输出转义。零值采用 `MaxResponseBytes`，后者也限制整个集合。

开启 `Config.GeoJSON.OmitLinks` 可省略 GeoJSON 集合的分页链接。两种模式下，引擎均生成计数和时间戳。`hits` 和零数量请求返回空的 `features` 数组。配置为零值时，引擎生成 WFS 要素 ID、编码属性并提供分页链接。
