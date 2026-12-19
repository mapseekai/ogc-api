package wmts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wmts"
)

const query = "SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=Roads&STYLE=default&FORMAT=image/png&TILEMATRIXSET=local&TILEMATRIX=10m&TILEROW=2&TILECOL=3"

func TestKVP(t *testing.T) {
	r, e := wmts.Parse(query, owscore.Limits{})
	if e != nil || r.Tile.TileMatrix != "10m" || r.Tile.TileRow != 2 {
		t.Fatal(r, e)
	}
	for _, q := range []string{query + "&tilerow=1", strings.ReplaceAll(query, "TILEROW=2", "TILEROW=-1"), strings.ReplaceAll(query, "VERSION=1.0.0", "VERSION=1.3.0")} {
		t.Run(q, func(t *testing.T) {
			if _, e := wmts.Parse(q, owscore.Limits{}); e == nil {
				t.Fatal("invalid request accepted")
			}

		})
	}
	info := strings.ReplaceAll(query, "REQUEST=GetTile", "REQUEST=GetFeatureInfo") + "&I=4&J=5&INFOFORMAT=application/json"
	if r, e := wmts.Parse(info, owscore.Limits{}); e != nil || r.FeatureInfo.InfoFormat != "application/json" {
		t.Fatal(r, e)
	}
	if _, e := wmts.Parse(strings.ReplaceAll(info, "FORMAT=image/png&", ""), owscore.Limits{}); e == nil {
		t.Fatal("KVP feature info accepted a missing tile format")
	}
	if _, e := wmts.Parse("SERVICE=WMTS&REQUEST=GetCapabilities&ACCEPTVERSIONS=1.3.0,1.0.0", owscore.Limits{}); e != nil {
		t.Fatal(e)
	}
	if _, e := wmts.Parse("SERVICE=WMTS&REQUEST=GetCapabilities&ACCEPTVERSIONS=1.3.0", owscore.Limits{}); e == nil {
		t.Fatal("bad negotiation accepted")
	}
}

func TestCapabilitiesAllAlias(t *testing.T) {
	for _, section := range []string{"All", "all"} {
		r, err := wmts.Parse("SERVICE=WMTS&REQUEST=GetCapabilities&SECTIONS="+section, owscore.Limits{})
		if err != nil || len(r.Capabilities.Sections) != 1 || r.Capabilities.Sections[0] != "All" {
			t.Fatal(r, err)
		}
	}
	if _, err := wmts.Parse("SERVICE=WMTS&REQUEST=GetCapabilities&SECTIONS=contents", owscore.Limits{}); err == nil {
		t.Fatal("unknown section accepted")
	}
}

func TestCapabilitiesParsePolicy(t *testing.T) {
	const base = "SERVICE=WMTS&REQUEST=GetCapabilities"
	policy := wmts.ParsePolicy{
		AcceptApplicationXML: true, FoldKeywords: true, TrimListItems: true,
		SplitDecodedCommas: true, StrictSections: true, CheckCapabilitiesVersion: true,
		CapabilitiesErrorOrder: wmts.VersionFormatSections,
	}
	const empty = base + "&ACCEPTVERSIONS=&ACCEPTFORMATS="
	if _, err := wmts.Parse(empty, owscore.Limits{}); err == nil {
		t.Fatal("default policy accepted empty negotiation lists")
	}
	policy.IgnoreEmptyAcceptLists = true
	got, err := wmts.ParseWithPolicy(empty, owscore.Limits{}, policy)
	if err != nil || !got.Capabilities.Parameters.Has("ACCEPTFORMATS") || len(got.Capabilities.AcceptVersions) != 0 {
		t.Fatalf("empty negotiation lists: %v %v", got, err)
	}
	request, err := wmts.ParseWithPolicy("SERVICE=wmts&REQUEST=GETCAPABILITIES&VERSION=0.9.0"+
		"&ACCEPTVERSIONS=9.0.0%2C+1.0.0+&ACCEPTFORMATS=+APPLICATION/XML+&SECTIONS=Contents%2C+OperationsMetadata+", owscore.Limits{}, policy)
	if err != nil {
		t.Fatal(err)
	}
	c := request.Capabilities
	if c.Version != "1.0.0" || c.RequestedVersion != "0.9.0" ||
		!slices.Equal(c.AcceptVersions, []string{"9.0.0", "1.0.0"}) ||
		!slices.Equal(c.Sections, []string{"Contents", "OperationsMetadata"}) ||
		policy.CapabilitiesMediaType(c.AcceptFormats) != "application/xml" {
		t.Fatalf("capabilities request %+v", c)
	}
	for _, tc := range []struct {
		name, query, locator string
		policy               wmts.ParsePolicy
	}{
		{"default XML format", base + "&ACCEPTFORMATS=application/xml", "ACCEPTFORMATS", wmts.ParsePolicy{}},
		{"default encoded comma", base + "&ACCEPTVERSIONS=9.0.0%2C1.0.0", "ACCEPTVERSIONS", wmts.ParsePolicy{}},
		{"strict alias", base + "&SECTIONS=all", "SECTIONS", policy},
		{"strict casing", base + "&SECTIONS=contents", "SECTIONS", policy},
		{"strict empty", base + "&SECTIONS=All,", "SECTIONS", policy},
		{"version without list", base + "&VERSION=0.0.0", "VERSION", policy},
		{"duplicate format", base + "&ACCEPTFORMATS=application/xml&acceptformats=text/xml", "ACCEPTFORMATS", policy},
		{"default section priority", base + "&SECTIONS=bad&ACCEPTFORMATS=bad", "SECTIONS", wmts.ParsePolicy{}},
		{"format before sections", base + "&SECTIONS=bad&ACCEPTFORMATS=bad", "ACCEPTFORMATS", policy},
		{"version before format", base + "&ACCEPTVERSIONS=0.0.0&SECTIONS=bad&ACCEPTFORMATS=bad", "ACCEPTVERSIONS", policy},
		{"format before version", base + "&ACCEPTVERSIONS=0.0.0&ACCEPTFORMATS=bad", "ACCEPTFORMATS",
			wmts.ParsePolicy{CapabilitiesErrorOrder: wmts.FormatVersionSections}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := wmts.ParseWithPolicy(tc.query, owscore.Limits{}, tc.policy)
			if err == nil || owscore.PublicError(err).Locator != tc.locator {
				t.Fatalf("expected %s, got %v", tc.locator, err)
			}
		})
	}
	if _, err := wmts.ParseWithPolicy(base, owscore.Limits{MaxQueryBytes: len(base) - 1}, policy); err == nil ||
		owscore.PublicError(err).Kind != owscore.TooLarge {
		t.Fatalf("compatibility mode relaxed the wire budget: %v", err)
	}
}

func TestCapabilitiesWithDecodedLists(t *testing.T) {
	parameters, err := kvp.FromDecoded([]kvp.DecodedParameter{
		{Name: "SERVICE", Value: "WMTS"},
		{Name: "REQUEST", Value: "GetCapabilities"},
		{Name: "SECTIONS", Items: []string{"Contents", "OperationsMetadata"}},
		{Name: "ACCEPTVERSIONS", Items: []string{"1.0.0"}},
		{Name: "ACCEPTFORMATS", Items: []string{"application/xml"}},
	}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	policy := wmts.ParsePolicy{AcceptApplicationXML: true, StrictSections: true}
	r, err := wmts.ParseParamsWithPolicy(parameters, owscore.KVP, policy)
	if err != nil || !slices.Equal(r.Capabilities.Sections, []string{"Contents", "OperationsMetadata"}) ||
		policy.CapabilitiesMediaType(r.Capabilities.AcceptFormats) != "application/xml" {
		t.Fatalf("decoded request %+v %v", r, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(query)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) { _, _ = wmts.Parse(s, owscore.Limits{MaxQueryBytes: 4096}) })
}

func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		if _, err := wmts.Parse(query, owscore.Limits{}); err != nil {
			b.Fatal(err)
		}
	}
}
