package cql2_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/cql2"
)

func TestEncodeTextRoundTrip(t *testing.T) {
	o := profile()
	o.QuotedPropertyNames = true
	o.Properties[`道路 "名称"`] = cql2.String
	o.TextDialect = cql2.TextDialect{Arithmetic: true, UnarySigns: true, ILike: true, Functions: map[string]cql2.FunctionSignature{
		"abs": {Parameters: []cql2.Type{cql2.Number}, Returns: cql2.Number},
	}}
	for _, input := range []string{
		`NOT ("道路 ""名称""" = '路😀 O''Brien\n\\' OR population>=9007199254740993 AND (population=1) IS NULL)`,
		`NOT (NOT active IS NOT NULL) IS NULL`,
		`name NOT ILIKE 'A%' AND ABS(- height) / (population + 1) - (height - 1e-4) > -1e-2`,
		`name NOT LIKE 'x_%' OR population BETWEEN 1 AND 10 AND population NOT IN (1,2,9007199254740993)`,
		`S_INTERSECTS(geom,GEOMETRYCOLLECTION(POINT Z(-1 2 3),MULTIPOINT Z((0 1 2),(1 2 3))))`,
		`S_INTERSECTS(geom,BBOX(170,-10,-170,10))`,
		`S_WITHIN(geom,POLYGON((0 0,1 0,1 1,0 0))) AND T_INTERSECTS(observed,INTERVAL('2024-01-01T00:00:00Z','..'))`,
		`height = 10e1024 OR height = .01e-1024 OR height = ` + strings.Repeat("1", 1024),
		`height = ` + strings.Repeat("1", 1022) + ".1",
	} {
		t.Run(input[:min(len(input), 56)], func(t *testing.T) {
			e, err := cql2.Parse(input, cql2.Text, o)
			if err != nil {
				t.Fatal(err)
			}
			original, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := cql2.EncodeText(e, o)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := cql2.Parse(wire, cql2.Text, o)
			if err != nil || !reflect.DeepEqual(e, decoded) {
				t.Fatalf("round trip changed expression: %q, %v", wire, err)
			}
			second, err := cql2.EncodeText(decoded, o)
			if err != nil || second != wire {
				t.Fatalf("encoding is not canonical: %q, %q, %v", wire, second, err)
			}
			after, err := json.Marshal(e)
			if err != nil || string(after) != string(original) {
				t.Fatalf("encoding mutated the input tree: %v", err)
			}
		})
	}
	o.TextDialect.LiteralBackslashes = true
	e, err := cql2.Parse(`name = 'C:\new\roads O''Brien'`, cql2.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := cql2.EncodeText(e, o)
	if err != nil || wire != `name = 'C:\new\roads O''Brien'` {
		t.Fatalf("literal backslash encoding = %q, %v", wire, err)
	}
}

func TestAlwaysQuotePropertyNames(t *testing.T) {
	o := profile()
	o.QuotedPropertyNames = true
	o.Properties[`a"b`] = cql2.Number
	o.Properties["and"] = cql2.Number
	expression, err := cql2.Parse(`height = 1 AND ("a""b" > 2 OR "and" IS NULL)`, cql2.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, quote := range []bool{false, true} {
		o.AlwaysQuotePropertyNames = quote
		want := `height = 1 AND ("a""b" > 2 OR "and" IS NULL)`
		if quote {
			want = `"height" = 1 AND ("a""b" > 2 OR "and" IS NULL)`
		}
		if text, err := cql2.EncodeText(expression, o); err != nil || text != want {
			t.Fatalf("quoted=%t: %q, %v", quote, text, err)
		}
	}
}

func TestEncodeTextRejectsMalformedAndOverBudget(t *testing.T) {
	o := profile()
	e, err := cql2.Parse(`name='O''Brien' AND population=9007199254740993`, cql2.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := cql2.EncodeText(e, o)
	if err != nil {
		t.Fatal(err)
	}
	o.Limits = cql2.Limits{MaxBytes: len(wire)}
	if actual, err := cql2.EncodeText(e, o); err != nil || actual != wire {
		t.Fatalf("exact byte boundary: %q %v", actual, err)
	}
	for _, tc := range []struct {
		limits cql2.Limits
		want   error
	}{{cql2.Limits{MaxBytes: len(wire) - 1}, cql2.ErrByteLimit}, {cql2.Limits{MaxNodes: 6}, cql2.ErrNodeLimit}, {cql2.Limits{MaxDepth: 2}, cql2.ErrDepthLimit}} {
		o.Limits = tc.limits
		if actual, err := cql2.EncodeText(e, o); actual != "" || !errors.Is(err, tc.want) || !errors.Is(err, cql2.ErrInvalid) {
			t.Fatalf("limit %+v: %q %v", tc.limits, actual, err)
		}
	}
	o.Limits = cql2.Limits{}
	cycle := cql2.Expression{Kind: cql2.Operation, Operator: cql2.Not, Args: make([]cql2.Expression, 1)}
	cycle.Args[0] = cycle
	for _, tc := range []struct {
		name string
		expr cql2.Expression
		want error
	}{
		{"cycle", cycle, cql2.ErrDepthLimit},
		{"predicate arity", cql2.Expression{Kind: cql2.Operation, Operator: cql2.Equal}, cql2.ErrSyntax},
		{"literal encoding", cql2.Expression{Kind: cql2.LiteralKind, Literal: &cql2.Literal{Type: cql2.String, Text: "\x00"}}, cql2.ErrUnrepresentable},
		{"invalid geometry", cql2.Expression{Kind: cql2.LiteralKind, Literal: &cql2.Literal{Type: cql2.GeometryType, Geometry: &cql2.Geometry{Type: "BBox", Bounds: []json.Number{"0", "0", "not-a-number", "1"}}}}, cql2.ErrSyntax},
		{"stray literal fields", cql2.Expression{Kind: cql2.LiteralKind, Literal: &cql2.Literal{Type: cql2.Boolean, Number: "1"}}, cql2.ErrSyntax},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if actual, err := cql2.EncodeText(tc.expr, o); actual != "" || !errors.Is(err, tc.want) {
				t.Fatalf("%q %v, want %v", actual, err, tc.want)
			}
		})
	}
	like, err := cql2.Parse(`name LIKE 'A%'`, cql2.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	o.Operators = nil
	if wire, err := cql2.EncodeText(like, o); wire != "" || !errors.Is(err, cql2.ErrUnsupported) {
		t.Fatalf("disabled operation: %q %v", wire, err)
	}
	e.Args[0].Args[0].PropertyType = cql2.Number
	if wire, err := cql2.EncodeText(e, o); wire != "" || !errors.Is(err, cql2.ErrType) {
		t.Fatalf("changed property type: %q %v", wire, err)
	}
}

func TestPreserveNumberSpelling(t *testing.T) {
	o := profile()
	o.PreserveNumberSpelling = true
	for _, test := range []struct {
		language cql2.Language
		input    string
	}{
		{cql2.Text, `height=-1.230E+002`},
		{cql2.JSON, `{"op":"=","args":[{"property":"height"},-1.230E+002]}`},
	} {
		e, err := cql2.Parse(test.input, test.language, o)
		if err != nil {
			t.Fatal(err)
		}
		literal := e.Args[1].Literal
		if literal.Number != "-123" || literal.NumberSpelling != "-1.230E+002" {
			t.Fatalf("%+v", literal)
		}
		const want = "height = -1.230E+002"
		if text, err := cql2.EncodeText(e, profile()); err != nil || text != "height = -123" {
			t.Fatalf("canonical %q: %v", text, err)
		}
		limited := o
		limited.Limits.MaxBytes = len(want)
		if text, err := cql2.EncodeText(e, limited); err != nil || text != want {
			t.Fatalf("preserved %q: %v", text, err)
		}
		limited.Limits.MaxBytes--
		if text, err := cql2.EncodeText(e, limited); text != "" || !errors.Is(err, cql2.ErrByteLimit) {
			t.Fatalf("over budget %q: %v", text, err)
		}
		for _, raw := range []string{"-124", "NaN", "-123 OR TRUE", "1e1025", strings.Repeat("9", 1025)} {
			literal.NumberSpelling = raw
			if text, err := cql2.EncodeText(e, o); text != "" || !errors.Is(err, cql2.ErrInvalid) {
				t.Fatalf("invalid spelling %q: %v", text, err)
			}
		}
	}
}

func TestScalarNumberLimits(t *testing.T) {
	o := profile()
	o.NumberLimits = cql2.NumberLimits{MaxBytes: 4096, MaxExponent: 1_000_000_000}
	for _, raw := range []string{"10e1000000000", "0.01e-1000000000", "0e-1025", strings.Repeat("1", 4096)} {
		t.Run(raw[:min(len(raw), 20)], func(t *testing.T) {
			for _, preserve := range []bool{false, true} {
				o.PreserveNumberSpelling = preserve
				expr, err := cql2.Parse(`{"op":"=","args":[{"property":"height"},`+raw+`]}`, cql2.JSON, o)
				if err != nil {
					t.Fatal(err)
				}
				text, err := cql2.EncodeText(expr, o)
				if err != nil || preserve && text != "height = "+raw {
					t.Fatalf("text: %q %v", text, err)
				}
				if parsed, err := cql2.Parse(text, cql2.Text, o); err != nil || !reflect.DeepEqual(expr, parsed) {
					t.Fatalf("roundtrip %q: %v", text, err)
				}
				if preserve {
					strict := o
					strict.Limits.MaxBytes = len(text) - 1
					if wire, err := cql2.EncodeText(expr, strict); !errors.Is(err, cql2.ErrByteLimit) || wire != "" {
						t.Fatal("aggregate byte limit ignored")
					}
					strict.Limits = o.Limits
					strict.NumberLimits = cql2.NumberLimits{}
					if wire, err := cql2.EncodeText(expr, strict); err == nil || wire != "" {
						t.Fatal("accepted over-budget spelling")
					}
				}
			}
		})
	}
	o.TextDialect.CoerceStringLiterals = true
	if _, err := cql2.Parse("height='1e1025'", cql2.Text, o); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"height=1e1000000001", "height='0e-1000000001'", "height=0e9223372036854775808", "height=" + strings.Repeat("2", 4097), "S_INTERSECTS(geom,POINT(1e-1025 2))"} {
		if _, err := cql2.Parse(input, cql2.Text, o); err == nil {
			t.Fatal("accepted input outside numeric limits")
		}
	}
	for _, limits := range []cql2.NumberLimits{{MaxBytes: -1}, {MaxBytes: 65537}, {MaxExponent: -1}, {MaxExponent: 1_000_000_001}} {
		o.NumberLimits = limits
		if !errors.Is(o.Validate(), cql2.ErrInvalidOptions) {
			t.Fatal(limits)
		}
	}
}

func TestForwardLexicalNumbers(t *testing.T) {
	options := profile()
	options.PropertyComparisons = true
	options.LexicalNumbers = true
	options.NumberLimits = cql2.NumberLimits{MaxBytes: 64, MaxExponent: 1_000_000_000}
	const wire = `+001.2300E-99999999999999999999999999999 < height AND height >= 0e1000000001`
	expr, err := cql2.Parse(wire, cql2.Text, options)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cql2.EncodeText(expr, options); err != nil || got != wire {
		t.Fatalf("round trip = %q, %v", got, err)
	}
	literal := expr.Args[0].Args[0].Literal
	if literal.Number != "1.2300E-99999999999999999999999999999" ||
		literal.NumberSpelling != "+001.2300E-99999999999999999999999999999" {
		t.Fatalf("unexpected lexical number %+v", literal)
	}
	legacy := options
	legacy.LexicalNumbers = false
	legacy.PreserveNumberSpelling = true
	for _, raw := range []string{"0e1000000001", "1e1000000001"} {
		if _, err := cql2.Parse("height = "+raw, cql2.Text, legacy); !errors.Is(err, cql2.ErrType) {
			t.Fatalf("legacy exponent limit for %q: %v", raw, err)
		}
	}
	if got, err := cql2.EncodeText(expr, legacy); err == nil || got != "" {
		t.Fatalf("legacy mode encoded lexical number: %q, %v", got, err)
	}
	ordinary, err := cql2.Parse("height = +001.2300E+2", cql2.Text, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cql2.EncodeText(ordinary, options); err != nil || got != "height = +001.2300E+2" {
		t.Fatalf("ordinary number in lexical mode = %q, %v", got, err)
	}

	options.Limits.MaxBytes = len(wire) - 1
	if _, err := cql2.Parse(wire, cql2.Text, options); !errors.Is(err, cql2.ErrByteLimit) {
		t.Fatalf("aggregate input limit: %v", err)
	}
	if got, err := cql2.EncodeText(expr, options); !errors.Is(err, cql2.ErrByteLimit) || got != "" {
		t.Fatalf("aggregate output limit: %q, %v", got, err)
	}
	options.Limits.MaxBytes = len(wire)
	if got, err := cql2.EncodeText(expr, options); err != nil || got != wire {
		t.Fatalf("aggregate output at limit: %q, %v", got, err)
	}
	literal.Number = "0"
	if got, err := cql2.EncodeText(expr, options); !errors.Is(err, cql2.ErrType) || got != "" {
		t.Fatalf("inconsistent number and spelling: %q, %v", got, err)
	}
	literal.NumberSpelling = "0 OR TRUE"
	if got, err := cql2.EncodeText(expr, options); !errors.Is(err, cql2.ErrSyntax) || got != "" {
		t.Fatalf("invalid spelling: %q, %v", got, err)
	}
}

func TestLexicalNumbersKeepOtherNumericLimits(t *testing.T) {
	options := profile()
	options.LexicalNumbers = true
	options.NumberLimits = cql2.NumberLimits{MaxBytes: 16, MaxExponent: 1_000_000_000}
	options.TextDialect.CoerceStringLiterals = true
	options.TextDialect.Functions = map[string]cql2.FunctionSignature{
		"int_only": {Parameters: []cql2.Type{cql2.Integer}, Returns: cql2.Boolean},
	}
	for _, tc := range []struct {
		input    string
		language cql2.Language
		category error
	}{
		{`{"op":"=","args":[{"property":"height"},0e1000000001]}`, cql2.JSON, cql2.ErrType},
		{`S_INTERSECTS(geom,POINT(0e1000000001 0))`, cql2.Text, cql2.ErrType},
		{`height = '0e1000000001'`, cql2.Text, cql2.ErrType},
		{`height = 1e+`, cql2.Text, cql2.ErrSyntax},
		{`height = 1e999999999999999`, cql2.Text, cql2.ErrByteLimit},
		{`int_only(1.5)`, cql2.Text, cql2.ErrType},
		{`int_only(1e1000000001)`, cql2.Text, cql2.ErrType},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if _, err := cql2.Parse(tc.input, tc.language, options); !errors.Is(err, tc.category) {
				t.Fatalf("parse error = %v, want %v", err, tc.category)
			}
		})
	}
	expr, err := cql2.Parse(`int_only(population) AND int_only('1')`, cql2.Text, options)
	if err != nil {
		t.Fatalf("integer operands: %v", err)
	}
	if got, err := cql2.EncodeText(expr, options); err != nil || got != `int_only(population) AND int_only(1)` {
		t.Fatalf("integer function round trip = %q, %v", got, err)
	}
	options.LexicalNumbers = false
	if _, err := cql2.Parse(`int_only(1)`, cql2.Text, options); err != nil {
		t.Fatalf("bounded integer literal: %v", err)
	}
}

func TestSmallNumberBudget(t *testing.T) {
	o := profile()
	o.NumberLimits = cql2.NumberLimits{MaxBytes: 4, MaxExponent: 99}
	for _, raw := range []string{"1e60", "1e-9", "1e99", ".5e8"} {
		expr, err := cql2.Parse("height="+raw, cql2.Text, o)
		if err != nil {
			t.Fatal(err)
		}
		text, err := cql2.EncodeText(expr, o)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if parsed, err := cql2.Parse(text, cql2.Text, o); err != nil || !reflect.DeepEqual(expr, parsed) {
			t.Fatalf("%q: %v", text, err)
		}
	}
}

func TestExplicitLogicalGrouping(t *testing.T) {
	o := profile()
	const input = `NOT height = 42 AND (height = 2 OR height = 3) OR height IS NULL`
	e, err := cql2.Parse(input, cql2.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := cql2.EncodeText(e, o); err != nil || text != input {
		t.Fatalf("default %q: %v", text, err)
	}
	o.ExplicitLogicalGrouping = true
	const want = `((NOT height = 42) AND (height = 2 OR height = 3)) OR height IS NULL`
	if text, err := cql2.EncodeText(e, o); err != nil || text != want {
		t.Fatalf("grouped %q: %v", text, err)
	}
	o.Limits.MaxBytes = len(want) - 1
	if text, err := cql2.EncodeText(e, o); text != "" || !errors.Is(err, cql2.ErrByteLimit) {
		t.Fatalf("over budget %q: %v", text, err)
	}
}

func FuzzEncodeTextRoundTrip(f *testing.F) {
	for _, input := range []string{`name='O''Brien' AND population=9007199254740993`, `NOT (height+2*-population>3 OR name ILIKE 'A%')`, `height=10e1024 OR height=.01e-1024`, `S_INTERSECTS(geom,POINT Z(1 2 3))`, `(FALSE IS NULL) IS NOT NULL`} {
		f.Add(input)
	}
	o := profile()
	o.TextDialect = cql2.TextDialect{Arithmetic: true, UnarySigns: true, ILike: true}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			return
		}
		e, err := cql2.Parse(input, cql2.Text, o)
		if err != nil {
			return
		}
		wire, err := cql2.EncodeText(e, o)
		if errors.Is(err, cql2.ErrNodeLimit) || errors.Is(err, cql2.ErrDepthLimit) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := cql2.Parse(wire, cql2.Text, o)
		if err != nil {
			t.Fatal(err)
		}
		second, err := cql2.EncodeText(parsed, o)
		if err != nil || second != wire {
			t.Fatalf("noncanonical wire %q, %q: %v", wire, second, err)
		}
	})
}
