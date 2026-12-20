# 独立解析 CQL2 和编码 Text

[English](cql2-extensions.md) · 简体中文 · [Features 过滤](features-filtering.zh-CN.md)

调用 `cql2.Parse`，传入 `cql2.Text` 或 `cql2.JSON`，即可校验过滤条件并得到带类型的表达式。宿主负责执行表达式与校验后端权限。

## 错误类别

解析和编码错误均匹配 `errors.Is(err, cql2.ErrInvalid)`。宿主可按更具体的类别处理失败。错误消息省略输入值。

| 类别 | 含义 |
| --- | --- |
| `ErrSyntax`、`ErrEncoding` | 语法或字符编码无效 |
| `ErrUnknownProperty`、`ErrType` | 属性不可用、类型无效或值不兼容 |
| `ErrByteLimit`、`ErrNodeLimit`、`ErrDepthLimit` | 超出字节、节点或嵌套深度上限 |
| `ErrUnsupported` | 已知能力未启用，或编码目标未声明相应函数 |
| `ErrInvalidOptions` | 策略无效或相互冲突 |
| `ErrUnrepresentable` | 目标 Text 配置无法保留传入的表示 |

解析器先检查字段、类型和预算，再报告未启用的能力。宿主可以只在收到 `ErrUnsupported` 时调用兼容解析器，并在两种解析器中执行相同的字段授权和资源限制。

```go
expression, err := cql2.Parse(filter, cql2.Text, options)
if errors.Is(err, cql2.ErrUnsupported) {
	expression, err = parseCompatibilityFilter(filter, options)
}
```

## 属性解析和源码位置

通过 `Options.Properties` 声明静态白名单，或保留 `Properties` 为 nil 并设置 `Options.ResolveProperty`。回调收到解码后的属性名。启用 `QuotedPropertyNames` 时，Text 也可使用含空格或转义双引号的属性名。属性不可用时返回 `false`。每次成功调用中，每个引用名只查询一次。共享回调须支持并发调用。Text、JSON 和编码校验均遵循此约定。

调用 `ParseWithSource` 可取得 Text 字面量的原始拼写。`result.Literals` 依出现顺序列出 UTF-8 半开字节区间。按每个区间的 `Path` 从 `result.Expression.Args` 逐层索引可找到字面量节点，索引从零开始。空路径指向根节点。例如，可用区间从原文切出 `1.0E+1`，而 AST 中的精确数值是 `10`。区间和几何字面量各占一条记录。需要读取原始字节时，由宿主保留输入字符串。

记录数和每条路径的长度分别受 `MaxNodes` 和 `MaxDepth` 限制。`MaxBytes` 限制输入长度。JSON 返回 nil 区间切片。

## Text 方言

每次调用可独立设置 `Options.TextDialect` 中的选项。JSON 使用标准配置。

| 字段 | 行为 |
| --- | --- |
| `Arithmetic` | 启用从左结合的二元 `*`、`/`、`+`、`-`。乘除高于加减，算术高于比较。 |
| `UnarySigns` | 启用标量表达式前的一元 `+` 或 `-`，优先级高于二元算术。紧贴数字的符号仍属于标准数字字面量。开启任一算术选项即可对标量加括号。 |
| `ILike` | 启用 `ILIKE` 和 `NOT ILIKE`，接受一个字符串操作数和一个字符串模式字面量。大小写处理由后端定义。 |
| `Functions` | 以小写 ASCII 标识符声明固定的 `FunctionSignature`。调用时忽略函数名大小写。签名声明参数和返回类型，空参数列表表示无参。AST 将函数名放在 `Function` 节点的 `Operator` 字段。 |
| `LiteralBackslashes` | 保留单引号字符串中的每个反斜杠。字符串内部的单引号写成两个单引号。默认按 CQL2 规则解码字符转义。 |
| `CoerceStringLiterals` | 允许比较、`IN` 列表、`BETWEEN` 边界或函数参数将字符串字面量转换为所需的数值、布尔值、日期或时间戳。转换保留数值精度，`Integer` 要求数学上的整数。布尔字符串接受大小写任意的 `true` 或 `false`。时间字符串遵循标准字面量语法。 |

解析 `name ILIKE 'A%' AND amount + 1 > 3` 时启用 `ILike` 和 `Arithmetic`。标准空间和时间谓词仍由 `Operators` 启用。属性引用继续由白名单或回调校验。

默认情况下，标量比较的第一个操作数必须引用属性，其余操作数不能引用属性。算术表达式和函数参数也遵守这条规则。例如，允许 `height + 1 > 3`，而 `height > width + 1` 需要开启 `PropertyComparisons`。

## 编码带类型的谓词

将 AST 和目标配置传给 `cql2.EncodeText`。编码器使用规范的操作符和转义，保留精确数值，并可展平相邻的同类 `AND` 或 `OR` 分组。非空的 `PropertyType` 必须与目标属性声明一致。目标允许扩展的带引号属性名时，设置 `QuotedPropertyNames`。

预算覆盖树遍历、逐次写入和输出 Text。表达式无效或无法表示时，编码器返回空字符串和错误。Text 几何沿用目标 CRS。来自 JSON 的几何包络或与目标定义不同的显式 CRS 元数据会返回 `ErrUnrepresentable`。
