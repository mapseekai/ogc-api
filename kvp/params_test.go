package kvp_test

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

func TestMultilineValuesAreOptIn(t *testing.T) {
	const raw = "filter=first%0D%0Asecond"
	if _, err := kvp.Parse(raw, owscore.Limits{}); err == nil {
		t.Fatal("default parser accepted multiline value")
	}
	p, err := kvp.ParseWithMultilineValue(raw, owscore.Limits{}, "FILTER")
	if err != nil {
		t.Fatal(err)
	}
	if value, ok, err := p.One("FILTER"); err != nil || !ok || value != "first\r\nsecond" {
		t.Fatalf("%q, %v, %v", value, ok, err)
	}
	for _, bad := range []string{"other=a%0Ab", "filter=a%00b", "filter=%FF", "filt%0Der=x"} {
		if _, err := kvp.ParseWithMultilineValue(bad, owscore.Limits{}, "FILTER"); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestDecodedMultilineValuesAreOptIn(t *testing.T) {
	fields := []kvp.DecodedParameter{{Name: "filter", Value: "line1\r\nline2"}}
	if _, err := kvp.FromDecoded(fields, owscore.Limits{}); err == nil {
		t.Fatal("default allows newlines")
	}
	params, err := kvp.FromDecodedWithMultilineValue(fields, owscore.Limits{}, "FILTER")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := params.One("FILTER"); err != nil || !ok || got != fields[0].Value {
		t.Fatal(got, ok, err)
	}
	for _, bad := range []kvp.DecodedParameter{
		{Name: "other", Value: "\n"}, {Name: "filter", Value: "\x00"}, {Name: "filter", Value: "\xff"},
		{Name: "filter", Items: []string{"\r"}}, {Name: "fil\nter", Value: "x"},
	} {
		if _, err := kvp.FromDecodedWithMultilineValue([]kvp.DecodedParameter{bad}, owscore.Limits{}, "FILTER"); err == nil {
			t.Fatalf("accepted %#v", bad)
		}
	}
}

func TestMultilineValuesByName(t *testing.T) {
	limits := owscore.Limits{}
	names := []string{"filter", "CQL_Filter"}
	raw := "FILTER=x%0Ay&cql_filter=z%0D%0Aw"
	fields := []kvp.DecodedParameter{{Name: "FILTER", Value: "x\ny"}, {Name: "cql_filter", Value: "z\r\nw"}}
	a, err := kvp.ParseWithMultilineValues(raw, limits, names...)
	if err != nil {
		t.Fatal(err)
	}
	b, err := kvp.FromDecodedWithMultilineValues(fields, limits, names...)
	if err != nil || !reflect.DeepEqual(a.All(), b.All()) {
		t.Fatal(a.All(), b.All(), err)
	}
	for _, p := range []kvp.Params{a, b} {
		for _, f := range fields {
			if v, ok, err := p.One(f.Name); err != nil || !ok || v != f.Value {
				t.Fatal(f, v, ok, err)
			}
		}
	}
	if _, err := kvp.ParseWithMultilineValues(raw+"&other=x%0Ay", limits, names...); err == nil {
		t.Fatal("accepted unrelated multiline value")
	}
	for _, f := range []kvp.DecodedParameter{{Name: "cql_filter", Items: []string{"a\nb"}}, {Name: "other", Value: "a\rb"}} {
		if _, err := kvp.FromDecodedWithMultilineValues([]kvp.DecodedParameter{f}, limits, names...); err == nil {
			t.Fatal(f)
		}
	}
}

func TestListLimitPreservesWireSemantics(t *testing.T) {
	for _, tc := range []struct {
		query   string
		maximum int
		want    []string
		present bool
		kind    owscore.Kind
	}{
		{"LAYERS=A%2CB,C", 2, []string{"A,B", "C"}, true, ""},
		{"LAYERS=%252C", 1, []string{"%2C"}, true, ""},
		{"LAYERS=,named,", 3, []string{"", "named", ""}, true, ""},
		{"LAYERS=", 1, []string{""}, true, ""},
		{"", 1, nil, false, ""},
		{"LAYERS=a,b", 1, nil, true, owscore.TooLarge},
		{"LAYERS=a&layers=b", 1, nil, true, owscore.InvalidParameter},
		{"LAYERS=a", -1, nil, false, owscore.InvalidParameter},
		{"LAYERS=a,b", 0, []string{"a", "b"}, true, ""},
	} {
		t.Run(fmt.Sprintf("%s/max=%d", tc.query, tc.maximum), func(t *testing.T) {
			p, err := kvp.Parse(tc.query, owscore.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			got, present, err := p.ListLimit("LAYERS", tc.maximum)
			if present != tc.present || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%v %t; want %v %t", got, present, tc.want, tc.present)
			}
			var protocolErr *owscore.Error
			if tc.kind == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.As(err, &protocolErr) || protocolErr.Kind != tc.kind {
				t.Fatalf("error %v; want %s", err, tc.kind)
			}
		})
	}
}

func TestParameters(t *testing.T) {
	p, err := kvp.Parse("service=WMS&STYLES=&LAYERS=a%2Cb,c&title=A%2BB+C&x=one&X=two", owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok, e := p.One("SERVICE"); e != nil || !ok || v != "WMS" {
		t.Fatal(v, ok, e)
	}
	if v, ok, e := p.One("styles"); e != nil || !ok || v != "" {
		t.Fatal(v, ok, e)
	}
	if _, ok, _ := p.One("missing"); ok {
		t.Fatal("missing field became present")
	}
	if v, _, _ := p.One("title"); v != "A+B C" {
		t.Fatal(v)
	}
	if _, _, e := p.One("x"); e == nil {
		t.Fatal("duplicate accepted")
	}
	layers, _, e := p.List("layers")
	if e != nil || len(layers) != 2 || layers[0] != "a,b" {
		t.Fatal(layers, e)
	}
}

func TestMalformedAndLimits(t *testing.T) {
	for _, q := range []string{"x=%", "x=%zz", "=a", "a=%00", "a=%FF"} {
		t.Run(q, func(t *testing.T) {
			if _, e := kvp.Parse(q, owscore.Limits{}); e == nil {
				t.Errorf("accepted %q", q)
			}

		})
	}
	for _, l := range []owscore.Limits{{MaxQueryBytes: 2}, {MaxParameters: 1}} {
		t.Run(fmt.Sprintf("limits_%v", l), func(t *testing.T) {
			if _, e := kvp.Parse("a=1&b=2", l); e == nil {
				t.Fatal("limit not enforced")
			}

		})
	}
}

func TestDecodedValuesPreserveQuerySemantics(t *testing.T) {
	values := url.Values{"layer": {"river+bank%2Cother,coast"}, "SERVICE": {}, "A": {"first"}, "a": {"second"}}
	p, err := kvp.FromValues(values, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	values["layer"][0] = "changed"
	got, present, err := p.List("LAYER")
	if err != nil || !present || !slices.Equal(got, []string{"river+bank%2Cother", "coast"}) || p.RawQuery() != "" {
		t.Fatalf("decoded list %v %v %v", got, present, err)
	}
	if value, present, err := p.One("service"); err != nil || !present || value != "" {
		t.Fatalf("empty parameter %q %v %v", value, present, err)
	}
	if _, present, err := p.One("request"); err != nil || present {
		t.Fatalf("missing parameter reported as present: %v", err)
	}
	if _, present, err := p.One("a"); err == nil || !present || !slices.Equal(p.All()["A"], []string{"first", "second"}) {
		t.Fatalf("repeated values not retained: %v %v", p.All(), err)
	}
}

func TestDecodedListItemsAndBudgets(t *testing.T) {
	field := kvp.DecodedParameter{Name: "LAYERS", Items: []string{"river,bank", "shore", ""}}
	p, err := kvp.FromDecoded([]kvp.DecodedParameter{field, {Name: "EMPTY_LIST", Items: []string{}}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	field.Items[0] = "changed"
	got, present, err := p.DecodedList("LAYERS")
	if err != nil || !present || !slices.Equal(got, []string{"river,bank", "shore", ""}) {
		t.Fatalf("explicit list %v %v %v", got, present, err)
	}
	got[0] = "also changed"
	if list, _, err := p.List("LAYERS"); err != nil || !slices.Equal(list, []string{"river,bank", "shore", ""}) {
		t.Fatalf("list read modified the published input: %v %v", list, err)
	}
	got, present, err = p.List("EMPTY_LIST")
	if err != nil || !present || got == nil || len(got) != 0 {
		t.Fatalf("empty list %v %v %v", got, present, err)
	}
	if _, _, err := p.ListLimit("LAYERS", 2); err == nil || owscore.PublicError(err).Kind != owscore.TooLarge {
		t.Fatalf("expected list budget error: %v", err)
	}
	for _, tc := range []struct {
		name string
		read func() error
	}{
		{"parameter count", func() error {
			_, err := kvp.FromValues(url.Values{"A": {"", ""}}, owscore.Limits{MaxParameters: 1})
			return err
		}},
		{"list bytes", func() error {
			_, err := kvp.FromDecoded([]kvp.DecodedParameter{{Name: "A", Items: []string{"", "", "", ""}}}, owscore.Limits{MaxQueryBytes: 4})
			return err
		}},
		{"merged parameter count", func() error {
			defaults, err := p.WithDefaults(map[string]string{"VERSION": "1.0.0"}, nil)
			if err != nil {
				return err
			}
			return defaults.CheckLimits(owscore.Limits{MaxParameters: 1})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.read()
			if err == nil || owscore.PublicError(err).Kind != owscore.TooLarge {
				t.Fatalf("expected query budget error: %v", err)
			}
		})
	}
	if _, err := kvp.FromValues(url.Values{"A": {"contains\nnewline"}}, owscore.Limits{}); err == nil {
		t.Fatal("accepted malformed decoded text")
	}
}

func TestLastValueRetainsBudgetAndListBoundaries(t *testing.T) {
	raw := "coVERAGE=old&COVERAGE=a%2Cb"
	p, err := kvp.Parse(raw, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	last := p.WithLastValues()
	items, present, err := last.List("COVERAGE")
	if err != nil || !present || !slices.Equal(items, []string{"a,b"}) || last.CheckUppercase() != nil {
		t.Fatal(items, present, err)
	}
	if p.CheckUppercase() == nil || p.Unique("coverage") == nil || last.CheckLimits(owscore.Limits{MaxParameters: 1}) == nil || last.RawQuery() != raw {
		t.Fatal("input or charged budget changed")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"SERVICE=WMS&STYLES=", "a=1&a=2", "a=%2C,%252F", "%", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, e := kvp.Parse(s, owscore.Limits{})
		if e == nil && p.RawQuery() != s {
			t.Fatal("raw query changed")
		}
	})
}

func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		_, err := kvp.Parse("SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=world&STYLE=default&FORMAT=image%2Fpng&TILEMATRIXSET=local&TILEMATRIX=L00&TILEROW=0&TILECOL=0", owscore.Limits{})
		if err != nil {
			b.Fatal(err)
		}
	}
}
