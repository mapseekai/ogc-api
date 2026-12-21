package wfs_test

import (
	"context"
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
