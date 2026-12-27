package features_test

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/features"
)

func TestPrepareQuery(t *testing.T) {
	o := features.Options{FilterProperties: []string{"name"}, Filter: &features.FilterOptions{
		Queryables: map[string]features.Queryable{"name": {Type: cql2.String}, "geom": {Type: cql2.GeometryType}},
		Operators:  []cql2.Operator{cql2.SIntersects}, Languages: []cql2.Language{cql2.Text},
	}}
	parse, err := o.PrepareQuery()
	if err != nil {
		t.Fatal(err)
	}
	o.FilterProperties[0] = "changed"
	o.Filter.Operators[0] = "changed"
	o.Filter.Languages[0] = cql2.JSON
	delete(o.Filter.Queryables, "geom")
	in := common.Query{"filter": "S_INTERSECTS(geom,POINT(1 2))", "name": "lake"}
	if _, err := features.ParseQuery(in, o); err == nil {
		t.Fatal("mutable policy not validated")
	}
	if parser, err := o.PrepareQuery(); err == nil || parser != nil {
		t.Fatal("invalid policy prepared")
	}
	if _, err := parse(common.Query{"filter": "unknown=1"}); !errors.Is(err, cql2.ErrUnknownProperty) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q, err := parse(in)
			if err != nil || q.Filter == nil || q.Properties["name"] != "lake" {
				t.Errorf("query %v err %v", q, err)
				return
			}
			q.Properties["name"] = "mutated"
		}()
	}
	wg.Wait()
}

func TestFeatureQueries(t *testing.T) {
	options := features.Options{DefaultLimit: 2, MaxLimit: 5, FilterProperties: []string{"name"}}
	query, err := features.ParseQuery(common.Query{"name": "a", "limit": "3", "bbox": "170,-10,-170,10"}, options)
	if err != nil || query.Properties["name"] != "a" || query.Limit != 3 {
		t.Fatal(query, err)
	}
	for _, bad := range []common.Query{{"limit": "0"}, {"limit": "-1"}, {"crs": common.CRS84}, {"datetime": "invalid"}} {
		t.Run(fmt.Sprint(bad), func(t *testing.T) {
			if _, err := features.ParseQuery(bad, options); err == nil {
				t.Fatal("accepted invalid query", bad)
			}

		})
	}
	for _, raw := range []string{"6", "18446744073709551616000"} {
		t.Run("clamp_"+raw, func(t *testing.T) {
			query, err := features.ParseQuery(common.Query{"limit": raw}, options)
			if err != nil || query.Limit != 5 {
				t.Fatal("feature limit must be clamped", query, err)
			}

		})
	}
	if err := (features.Options{FilterProperties: []string{"limit"}}).Validate(); err == nil {
		t.Fatal("reserved filter accepted")
	}
}

func TestOffsetPaginationIsExplicitAndIndependentOfCursor(t *testing.T) {
	options := features.Options{DefaultLimit: 2, MaxLimit: 5, OffsetPagination: true}
	for _, input := range []common.Query{{}, {"cursor": "opaque+雪%27"}} {
		query, err := features.ParseQuery(input, options)
		if err != nil || query.Offset != nil || query.Cursor != input["cursor"] {
			t.Fatal("legacy cursor/default mode changed", query, err)
		}
	}
	for _, tc := range []struct {
		value    string
		expected uint64
	}{{"0", 0}, {"01", 1}, {"18446744073709551615", math.MaxUint64}} {
		query, err := features.ParseQuery(common.Query{"offset": tc.value, "limit": "999999999999999999999999999"}, options)
		if err != nil || query.Offset == nil || *query.Offset != tc.expected || query.Limit != 5 || query.Cursor != "" {
			t.Fatal("offset/limit compatibility lost", tc, query, err)
		}
		*query.Offset = 42
		next, err := features.ParseQuery(common.Query{"offset": tc.value}, options)
		if err != nil || *next.Offset != tc.expected {
			t.Fatal("retained offset aliases another request", next, err)
		}
	}
	for _, input := range []common.Query{{"offset": ""}, {"offset": "-1"}, {"offset": "+1"}, {"offset": "1.0"}, {"offset": "1e2"}, {"offset": "18446744073709551616"}, {"offset": "雪"}, {"offset": "0", "cursor": ""}, {"offset": "0", "cursor": "opaque"}} {
		if _, err := features.ParseQuery(input, options); err == nil || common.PublicError(err).Status != 400 {
			t.Fatal("ambiguous/invalid offset accepted", input, err)
		}
	}
	for _, raw := range []string{"offset=0&offset=1", "offset=0&offset=0"} {
		if _, err := common.ParseQuery(raw, 4096, 16); err == nil {
			t.Fatal("duplicate offset accepted", raw)
		}
	}
	if _, err := features.ParseQuery(common.Query{"offset": "0"}, features.Options{}); err == nil {
		t.Fatal("offset silently accepted without Reader capability")
	}
	if err := (features.Options{FilterProperties: []string{"offset"}}).Validate(); err == nil {
		t.Fatal("offset registered as an unrelated string filter")
	}
	if _, err := features.ParseItemQuery(common.Query{"offset": "0"}, options); err == nil {
		t.Fatal("item request accepted page position")
	}
}

func TestOptionalQuerySyntax(t *testing.T) {
	options := features.Options{Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"road name": {Type: cql2.String}}, QuotedPropertyNames: true}, Datetime: &common.DatetimeOptions{AllowLeapSecond: true}}
	prepared := options.Defaults()
	options.Datetime.AllowLeapSecond = false
	options.Filter.QuotedPropertyNames = false
	values := common.Query{"datetime": "2017-01-01t00:59:60+01:00", "filter": `"road name" = 'Main'`}
	got, err := features.ParseQuery(values, prepared)
	if err != nil || got.Datetime == nil || got.Datetime.Start.Unix() != 1483228800 || got.Filter == nil || got.Filter.Expression.Args[0].Property != "road name" {
		t.Fatalf("%+v %v", got, err)
	}
	for key, value := range values {
		if _, err := features.ParseQuery(common.Query{key: value}, options); err == nil {
			t.Fatal(key)
		}
	}
}

func TestFeatureFilterQueryMixingAndParameterPolicy(t *testing.T) {
	options := features.Options{FilterProperties: []string{"name"}, Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"name": {Type: cql2.String}, "count": {Type: cql2.Integer}, "geom": {Type: cql2.GeometryType}}, Operators: []cql2.Operator{cql2.SIntersects}}}
	values := common.Query{"bbox": "170,-10,-170,10", "datetime": "2024-01-01T00:00:00Z/..", "limit": "2", "cursor": "opaque", "name": "legacy", "filter": "count>=9007199254740993"}
	query, err := features.ParseQuery(values, options)
	if err != nil {
		t.Fatal(err)
	}
	if query.Filter == nil || query.Filter.Language != cql2.Text || query.Filter.Expression.Operator != cql2.GreaterEqual || query.Filter.Expression.Args[0].PropertyType != cql2.Integer || string(query.Filter.Expression.Args[1].Literal.Number) != "9007199254740993" || len(query.BBox) != 4 || query.BBox[0] != 170 || query.BBox[2] != -170 || query.Datetime.Start == nil || query.Datetime.End != nil || query.Properties["name"] != "legacy" || query.Cursor != "opaque" {
		t.Fatal(query)
	}
	values["name"] = "changed"
	query.Properties["name"] = "owned"
	if values["name"] != "changed" {
		t.Fatal("property map aliases input")
	}
	for _, input := range []common.Query{
		{"filter": ""}, {"filter": "  "}, {"filter-lang": "cql2-text"}, {"filter-crs": common.CRS84},
		{"filter": "count=1", "filter-lang": ""}, {"filter": "count=1", "filter-lang": "sql"}, {"filter": "count=1", "filter-lang": "CQL2-TEXT"},
		{"filter": "count=1", "filter-crs": ""}, {"filter": "count=1", "filter-crs": "http://www.opengis.net/def/crs/EPSG/0/3857"},
		{"filter": "unknown=1"}, {"filter": "count='1'"}, {"filter": "name LIKE 'a%'"}, {"filter": "S_INTERSECTS(geom,POINT(1 2 3))", "filter-crs": common.CRS84},
		{"filter": "count=1", "unknown": "x"},
	} {
		if _, err := features.ParseQuery(input, options); err == nil || common.PublicError(err).Status != 400 {
			t.Fatal("invalid filter was accepted or misclassified", input, err)
		}
	}
	for _, raw := range []string{"filter=count%3D1&filter=count%3D2", "filter=count%3D1&filter-lang=cql2-text&filter-lang=cql2-json", "filter=count%3D1&filter-crs=a&filter-crs=b"} {
		if _, err := common.ParseQuery(raw, 65536, 128); err == nil {
			t.Fatal("duplicate filter parameter accepted")
		}
	}
	if _, err := features.ParseQuery(common.Query{"filter": "count=1"}, features.Options{}); err == nil {
		t.Fatal("CQL2 implicitly enabled")
	}
	if err := (features.Options{FilterProperties: []string{"filter-crs"}}).Validate(); err == nil {
		t.Fatal("filter-crs reserved-name gap")
	}
	if _, err := features.ParseQuery(common.Query{"filter-crs": "x"}, features.Options{FilterProperties: []string{"filter-crs"}}); err == nil {
		t.Fatal("invalid direct policy accepted")
	}
	if err := (features.Options{FilterProperties: []string{"name"}, Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"name": {Type: cql2.Number}}}}).Validate(); err == nil {
		t.Fatal("legacy string predicate type changed")
	}
}

func TestFeatureFilterJSONAndCRS(t *testing.T) {
	options := features.Options{Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"geom": {Type: cql2.GeometryType}}, Operators: []cql2.Operator{cql2.SIntersects}}}
	query, err := features.ParseQuery(common.Query{"filter": `{"op":"s_intersects","args":[{"property":"geom"},{"type":"Point","coordinates":[1,2,3]}]}`, "filter-lang": "cql2-json"}, options)
	if err != nil {
		t.Fatal(err)
	}
	if query.Filter.Expression.Args[1].Literal.Geometry.CRS != common.CRS84h || query.Filter.CRS != "" {
		t.Fatal(query.Filter)
	}
	query, err = features.ParseQuery(common.Query{"filter": "S_INTERSECTS(geom,POINT(1 2))", "filter-crs": common.CRS84}, options)
	if err != nil || query.Filter.CRS != common.CRS84 {
		t.Fatal(query.Filter, err)
	}
	options.Filter.Languages = []cql2.Language{cql2.Text}
	if _, err := features.ParseQuery(common.Query{"filter": "true", "filter-lang": "cql2-json"}, options); err == nil {
		t.Fatal("unsupported collection language accepted")
	}
}

func TestFilterURLDecodedOnce(t *testing.T) {
	options := features.Options{Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"name": {Type: cql2.String}}}}
	values, err := common.ParseQuery("filter=name%3D%27a%2Bb%2527%E9%9B%AA%27", 65536, 128)
	if err != nil {
		t.Fatal(err)
	}
	query, err := features.ParseQuery(values, options)
	if err != nil {
		t.Fatal(err)
	}
	if got := query.Filter.Expression.Args[1].Literal.Text; got != "a+b%27雪" {
		t.Fatalf("double-decoded literal %q", got)
	}
}

func TestFilter4096ByteBudgetAfterURLDecoding(t *testing.T) {
	const budget = 4096
	options := features.Options{Filter: &features.FilterOptions{
		Queryables: map[string]features.Queryable{"name": {Type: cql2.String}},
		Limits:     cql2.Limits{MaxBytes: budget},
	}}
	for _, language := range []cql2.Language{cql2.Text, cql2.JSON} {
		for _, seed := range []string{"x", "雪😀+%27"} {
			for _, size := range []int{budget - 1, budget, budget + 1} {
				t.Run(fmt.Sprintf("%s/%s/%d", language, seed, size), func(t *testing.T) {
					prefix, suffix := "name='", "'"
					if language == cql2.JSON {
						prefix, suffix = `{"op":"=","args":[{"property":"name"},"`, `"]}`
					}
					available := size - len(prefix) - len(suffix)
					literal := strings.Repeat(seed, available/len(seed))
					literal += strings.Repeat("x", available-len(literal))
					input := prefix + literal + suffix
					if len(input) != size || !utf8.ValidString(input) {
						t.Fatal("incorrect UTF-8 byte-boundary fixture", len(input), size)
					}
					parameters := url.Values{"filter": {input}}
					if language == cql2.JSON {
						parameters.Set("filter-lang", string(language))
					}
					encoded := parameters.Encode()
					// URL escaping expands even a valid 4096-byte expression. It is
					// the decoded UTF-8 expression, not the URI or rune count, that
					// consumes this independently configured filter budget.
					if len(encoded) <= size || seed != "x" && utf8.RuneCountInString(input) >= size {
						t.Fatal("fixture does not distinguish encoded bytes/runes", len(encoded), size)
					}
					values, err := common.ParseQuery(encoded, 64<<10, 128)
					if err != nil || values["filter"] != input {
						t.Fatal("transport rejected or changed the bounded expression", err)
					}
					query, err := features.ParseQuery(values, options)
					if size > budget {
						public := common.PublicError(err)
						if err == nil || public.Status != 400 || public.Code != "InvalidParameterValue" || !errors.Is(err, cql2.ErrInvalid) {
							t.Fatal("4097 decoded bytes accepted or misclassified", err)
						}
						return
					}
					if err != nil || query.Filter == nil || query.Filter.Language != language || query.Filter.Expression.Args[1].Literal.Text != literal {
						t.Fatal("boundary expression/literal changed", err)
					}
					if language == cql2.Text {
						values["filter-lang"] = string(cql2.Text)
						explicit, err := features.ParseQuery(values, options)
						if err != nil || explicit.Filter.Expression.Args[1].Literal.Text != literal {
							t.Fatal("explicit Text differs from default Text at boundary", err)
						}
					}
				})
			}
		}
	}
	// Trimming whitespace before measuring would incorrectly accept this input.
	exact := "name='" + strings.Repeat("x", budget-len("name=''")) + "'"
	if _, err := features.ParseQuery(common.Query{"filter": exact + " "}, options); !errors.Is(err, cql2.ErrInvalid) {
		t.Fatal("over-budget trailing whitespace bypassed the byte limit", err)
	}
	for _, raw := range []string{"filter=name%3D%27bad%ZZ%27", "filter=name%3D%27%FF%27"} {
		if _, err := common.ParseQuery(raw, 64<<10, 128); err == nil || common.PublicError(err).Status != 400 {
			t.Fatal("malformed URL encoding/UTF-8 accepted", raw, err)
		}
	}
}

func ExampleParseQuery() {
	options := features.Options{Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"population": {Type: cql2.Integer}}}}
	values, _ := common.ParseQuery("filter=population%3E%3D9007199254740993&limit=5", 65536, 128)
	query, err := features.ParseQuery(values, options)
	if err != nil {
		panic(err)
	}
	fmt.Println(query.Filter.Expression.Operator, query.Filter.Expression.Args[0].Property, query.Filter.Expression.Args[1].Literal.Number, query.Limit)
	// The external Reader visits this AST and ANDs it with the other Query fields.
	// Output: >= population 9007199254740993 5
}

func FuzzParseQuery(f *testing.F) {
	for _, raw := range []string{"filter=name%3D%27a%27", "filter=%7B%22op%22%3A%22%3D%22%2C%22args%22%3A%5B%7B%22property%22%3A%22name%22%7D%2C%22a%22%5D%7D&filter-lang=cql2-json", "filter=name%20IS%20NULL&bbox=170,-10,-170,10", "filter-lang=cql2-text", "filter=&filter=1", "offset=0", "offset=18446744073709551615&limit=1", "offset=18446744073709551616", "offset=1&cursor=", "offset=1&offset=2"} {
		f.Add(raw)
	}
	options := features.Options{OffsetPagination: true, FilterProperties: []string{"name"}, Filter: &features.FilterOptions{Queryables: map[string]features.Queryable{"name": {Type: cql2.String}}}}
	f.Fuzz(func(t *testing.T, raw string) {
		values, err := common.ParseQuery(raw, 65536, 128)
		if err != nil {
			return
		}
		query, err := features.ParseQuery(values, options)
		if err == nil && values["filter"] != "" && query.Filter == nil {
			t.Fatal("filter was dropped")
		}
		if _, present := values["offset"]; err == nil && present && query.Offset == nil {
			t.Fatal("explicit offset was dropped")
		}
	})
}
