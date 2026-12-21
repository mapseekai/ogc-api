package wfs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/wfs"
)

func TestExactFESNumbers(t *testing.T) {
	var received *cql2.Expression
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		received = q.Filter
		return wfs.Page{}, nil
	})
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "price", Type: cql2.Number})
	cfg.XMLFilter.ExactNumbers = true
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	opts := cql2.Options{Properties: map[string]cql2.Type{"price": cql2.Number, "label": cql2.String}, PropertyComparisons: true, AlwaysQuotePropertyNames: true}
	for _, tc := range []struct{ raw, want string }{
		{"9007199254740993", "9007199254740993"}, {"1e400", "1e400"}, {"-1E-400", "-1e-400"}, {"+000.1250", "0.125"}, {"10e1024", "1e1025"},
		{"1e1025", ""}, {"1e-1025", ""}, {"0x2p3", ""}, {"NaN", ""}, {"INF", ""}, {"1e+", ""}, {strings.Repeat("1", 1025), ""},
	} {
		t.Run(tc.raw[:min(len(tc.raw), 24)], func(t *testing.T) {
			filter := `<f:Filter` + fesPrefix + `><f:And><f:PropertyIsLessThan><f:Literal>` + tc.raw + `</f:Literal><f:ValueReference>price</f:ValueReference></f:PropertyIsLessThan><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:And></f:Filter>`
			for _, input := range []wfs.Input{
				{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
				post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
			} {
				received = nil
				if tc.want == "" {
					data, _ := request(t, engine, input, 400)
					assertContains(t, data, `locator="FILTER"`)
					if received != nil {
						t.Fatal("invalid literal reached Reader")
					}
					continue
				}
				request(t, engine, input, 200)
				if received == nil || string(received.Args[0].Args[0].Literal.Number) != tc.want {
					t.Fatalf("FES %q: %#v", tc.raw, received)
				}
				text, err := cql2.EncodeText(*received, opts)
				if err != nil || !strings.HasSuffix(text, ` < "price" AND "label" IS NULL`) {
					t.Fatalf("text %q: %v", text, err)
				}
				parsed, err := cql2.Parse(text, cql2.Text, opts)
				if err != nil || !reflect.DeepEqual(*received, parsed) {
					t.Fatalf("round trip %q: %v", text, err)
				}
				small := opts
				small.Limits.MaxBytes = len(text) - 1
				if text, err := cql2.EncodeText(*received, small); text != "" || !errors.Is(err, cql2.ErrByteLimit) {
					t.Fatalf("over budget %q: %v", text, err)
				}
			}
		})
	}
	cfg.XMLFilter.ExactNumbers = false
	legacy, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const filter = `<f:Filter><f:PropertyIsEqualTo><f:ValueReference>price</f:ValueReference><f:Literal>1e400</f:Literal></f:PropertyIsEqualTo></f:Filter>`
	request(t, legacy, post(getRoadsXML+fesPrefix+getRoadsQuery+`>`+filter+`</wfs:Query></wfs:GetFeature>`), 400)
}

func TestWFSExactNumericFilter(t *testing.T) {
	var received *cql2.Expression
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		received = q.Filter
		first, second := fixtureFeature(), fixtureFeature()
		second.ID = "second"
		first.Properties["price"] = json.RawMessage(`"1e400"`)
		second.Properties["price"] = json.RawMessage(`"NaN"`)
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{first, second}}, nil
	})
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "price", Type: cql2.String, FilterType: cql2.Number})
	cfg.XMLFilter.PreserveNumberSpelling = true
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=transport:roads"}, 200)
	assertContains(t, schema, `name="price" type="xsd:string"`)
	options := cql2.Options{
		Properties:          map[string]cql2.Type{"price": cql2.Number, "label": cql2.String},
		PropertyComparisons: true, AlwaysQuotePropertyNames: true, PreserveNumberSpelling: true, ExplicitLogicalGrouping: true,
	}
	for _, tc := range []struct {
		raw    string
		status int
	}{
		{"9007199254740993.0123456789", 200}, {"1e400", 200}, {"-1E-400", 200}, {"+001.2300E+2", 200}, {"10E1024", 200},
		{"NaN", 400}, {"Inf", 400}, {"1e-1025", 400}, {strings.Repeat("2", 1025), 400},
	} {
		raw := tc.raw
		t.Run(raw[:min(len(raw), 30)], func(t *testing.T) {
			filter := `<f:Filter` + fesPrefix + `><f:And><f:Not><f:PropertyIsLessThan><f:Literal> ` + raw + ` </f:Literal><f:ValueReference>price</f:ValueReference></f:PropertyIsLessThan></f:Not><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:And></f:Filter>`
			for _, input := range []wfs.Input{
				{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
				post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
			} {
				received = nil
				body, _ := request(t, engine, input, tc.status)
				if tc.status == 400 {
					assertContains(t, body, `locator="FILTER"`)
					if received != nil {
						t.Fatal("invalid numeric filter reached Reader")
					}
					continue
				}
				assertContains(t, body, `<transport:price>1e400</transport:price>`, `<transport:price>NaN</transport:price>`)
				if received == nil {
					t.Fatal("missing filter")
				}
				text, err := cql2.EncodeText(*received, options)
				if err != nil || text != `(NOT `+raw+` < "price") AND "label" IS NULL` {
					t.Fatalf("text %q: %v", text, err)
				}
				parsed, err := cql2.Parse(text, cql2.Text, options)
				if err != nil || !reflect.DeepEqual(*received, parsed) {
					t.Fatalf("round trip %q: %v", text, err)
				}
			}
		})
	}
	cfg.Collections[0].Fields[0].FilterType = cql2.GeometryType
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted non-scalar filter type")
	}
}

func TestFESNumberLimits(t *testing.T) {
	var received *cql2.Expression
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		received = q.Filter
		return wfs.Page{}, nil
	})
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "exact", Type: cql2.String, FilterType: cql2.Number})
	cfg.Limits.MaxQueryBytes = 4096
	cfg.XMLFilter.PreserveNumberSpelling = true
	base, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.XMLFilter.NumberLimits = cql2.NumberLimits{MaxBytes: 1052, MaxExponent: 1025}
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	o := cql2.Options{
		Properties:   map[string]cql2.Type{"exact": cql2.Number},
		NumberLimits: cfg.XMLFilter.NumberLimits, Limits: cql2.Limits{MaxBytes: 4096},
		PropertyComparisons: true, AlwaysQuotePropertyNames: true, PreserveNumberSpelling: true,
	}
	for _, tc := range []struct {
		raw    string
		status int
	}{
		{"1e1025", 200}, {"0e-1025", 200}, {"0." + strings.Repeat("3", 1050), 200},
		{"1e1026", 400}, {"0e-1026", 400}, {"0." + strings.Repeat("4", 1051), 400}, {"1e--2", 400}, {"NaN", 400},
	} {
		t.Run(tc.raw[:min(len(tc.raw), 16)], func(t *testing.T) {
			filter := `<f:Filter` + fesPrefix + `><f:PropertyIsLessThan><f:Literal>` + tc.raw + `</f:Literal><f:ValueReference>exact</f:ValueReference></f:PropertyIsLessThan></f:Filter>`
			for _, target := range []*wfs.Engine{base, engine} {
				status := tc.status
				if target == base {
					status = 400
				}
				for _, input := range []wfs.Input{
					{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
					post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
				} {
					received = nil
					body, _ := request(t, target, input, status)
					if status == 400 {
						assertContains(t, body, `locator="FILTER"`)
						if received != nil {
							t.Fatal("invalid filter reached Reader")
						}
						continue
					}
					if received == nil {
						t.Fatal("missing filter")
					}
					text, err := cql2.EncodeText(*received, o)
					if err != nil || text != tc.raw+` < "exact"` {
						t.Fatalf("text %q: %v", text, err)
					}
				}
			}
		})
	}
	cfg.XMLFilter.PreserveNumberSpelling = false
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted numeric limits for float64")
	}
	cfg.XMLFilter.ExactNumbers = true
	cfg.XMLFilter.NumberLimits.MaxBytes = -1
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted invalid limits")
	}
}

func TestFESLexicalNumbers(t *testing.T) {
	var received *cql2.Expression
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		received = q.Filter
		return wfs.Page{}, nil
	})
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields,
		wfs.Field{Name: "exact", Type: cql2.String, FilterType: cql2.Number},
		wfs.Field{Name: "counter", Type: cql2.Integer},
	)
	cfg.XMLFilter.LexicalNumbers = true
	cfg.XMLFilter.NumberLimits = cql2.NumberLimits{MaxBytes: 48}
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	options := cql2.Options{
		Properties:          map[string]cql2.Type{"exact": cql2.Number},
		NumberLimits:        cfg.XMLFilter.NumberLimits,
		PropertyComparisons: true, AlwaysQuotePropertyNames: true, LexicalNumbers: true,
	}
	for _, tc := range []struct {
		field, raw, number string
	}{
		{"exact", "0e1000000001", "0e1000000001"},
		{"exact", "1e1000000001", "1e1000000001"},
		{"exact", "+001.50E-999999999999999999999999999999", "1.50E-999999999999999999999999999999"},
		{"exact", "1e+" + strings.Repeat("9", 45), "1e+" + strings.Repeat("9", 45)},
		{"exact", "1e+" + strings.Repeat("9", 46), ""},
		{"exact", "1e+-2", ""},
		{"exact", "1e", ""},
		{"exact", "NaN", ""},
		{"counter", "9223372036854775808", ""},
		{"counter", "1e1000000001", ""},
	} {
		t.Run(tc.field+"/"+tc.raw, func(t *testing.T) {
			filter := `<f:Filter` + fesPrefix + `><f:PropertyIsLessThan><f:Literal> ` + tc.raw + ` </f:Literal><f:ValueReference>` + tc.field + `</f:ValueReference></f:PropertyIsLessThan></f:Filter>`
			for _, input := range []wfs.Input{
				{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
				post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
			} {
				received = nil
				if tc.number == "" {
					data, _ := request(t, engine, input, 400)
					assertContains(t, data, `locator="FILTER"`)
					if received != nil {
						t.Fatal("invalid literal reached Reader")
					}
					continue
				}
				request(t, engine, input, 200)
				if received == nil || received.Args[0].Literal == nil || received.Args[1].Property != tc.field {
					t.Fatalf("lost FES operand order: %+v", received)
				}
				value := received.Args[0].Literal
				if string(value.Number) != tc.number || value.NumberSpelling != tc.raw {
					t.Fatalf("numeric literal = %+v", value)
				}
				text, err := cql2.EncodeText(*received, options)
				if err != nil || text != tc.raw+` < "exact"` {
					t.Fatalf("text %q: %v", text, err)
				}
				decoded, err := cql2.Parse(text, cql2.Text, options)
				if err != nil || !reflect.DeepEqual(*received, decoded) {
					t.Fatalf("round trip %q: %v", text, err)
				}
			}
		})
	}
}

func BenchmarkFESNumber(b *testing.B) {
	for _, mode := range []string{"default", "exact"} {
		cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil })
		cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "price", Type: cql2.Number})
		cfg.XMLFilter.ExactNumbers = mode == "exact"
		engine, err := wfs.New(cfg)
		if err != nil {
			b.Fatal(err)
		}
		for _, tc := range []struct{ name, literal string }{{"short", "12.34"}, {"long", "0." + strings.Repeat("1", 1000)}, {"exponent", "1e300"}} {
			b.Run(mode+"/"+tc.name, func(b *testing.B) {
				filter := `<f:Filter` + fesPrefix + `><f:PropertyIsEqualTo><f:ValueReference>price</f:ValueReference><f:Literal>` + tc.literal + `</f:Literal></f:PropertyIsEqualTo></f:Filter>`
				input := wfs.Input{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)}
				for b.Loop() {
					plan, err := engine.Handle(b.Context(), input)
					if err != nil {
						b.Fatal(err)
					}
					if err = plan.Finish(0, nil); err != nil || plan.Status != 200 {
						b.Fatalf("status=%d error=%v", plan.Status, err)
					}
				}
			})
		}
	}
}
