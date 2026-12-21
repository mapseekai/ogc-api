package api_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
)

const (
	conformanceRelation = "http://www.opengis.net/def/rel/ogc/1.0/conformance"
	coreClass           = "http://www.opengis.net/spec/ogcapi-features-1/1.0/conf/core"
	geoJSONClass        = "http://www.opengis.net/spec/ogcapi-features-1/1.0/conf/geojson"
)

func TestIndependentLandingPage(t *testing.T) {
	const prefix = "https://example.test/a/b%2Fc/%E9%81%93%E8%B7%AF"
	d := api.LandingPageDeclaration{BaseURL: prefix + "/", Title: "A & B", Relations: []string{"data", "self", conformanceRelation, "conformance"}}
	for _, slash := range []bool{true, false} {
		d.SelfTrailingSlash = slash
		data, err := api.EncodeLandingPage(d)
		if err != nil {
			t.Fatal(err)
		}
		self := prefix
		if slash {
			self += "/"
		}
		want := common.LandingPage{Title: d.Title, Links: []common.Link{
			{Href: prefix + "/collections", Rel: "data", Type: common.JSON},
			{Href: self, Rel: "self", Type: common.JSON},
			{Href: prefix + "/conformance", Rel: conformanceRelation, Type: common.JSON},
			{Href: prefix + "/conformance", Rel: "conformance", Type: common.JSON},
		}}
		var page common.LandingPage
		if json.Unmarshal(data, &page) != nil || !reflect.DeepEqual(page, want) || strings.Contains(string(data), "description") {
			t.Fatal(string(data))
		}
	}
	d.BaseURL = "https://example.test/组/"
	d.Title = ""
	d.PreserveEmptyText = true
	d.Relations = []string{"service-desc"}
	data, err := api.EncodeLandingPage(d)
	if err != nil || string(data) != `{"title":"","description":"","links":[{"href":"https://example.test/%E7%BB%84/api","rel":"service-desc","type":"application/vnd.oai.openapi+json;version=3.0"}]}` {
		t.Fatal(string(data), err)
	}
}

func TestIndependentDiscoveryBudgets(t *testing.T) {
	const base = "https://example.test/a/b"
	classes := []string{geoJSONClass, coreClass}
	landing := api.LandingPageDeclaration{BaseURL: base, Title: "A < B", Relations: []string{"self", "data", "conformance"}}
	conformance := api.ConformanceDeclaration{ConformsTo: classes}
	full := api.Catalog{BaseURL: base, Title: landing.Title, ConformsTo: classes, MetadataBudget: 2048}
	if _, err := api.EncodeDiscovery(full); err == nil {
		t.Fatal("full discovery unexpectedly fits in 2048 bytes")
	}
	for name, encode := range map[string]func(int) ([]byte, error){
		"landing": func(limit int) ([]byte, error) {
			landing.MaxDocumentBytes = limit
			return api.EncodeLandingPage(landing)
		},
		"conformance": func(limit int) ([]byte, error) {
			conformance.MaxDocumentBytes = limit
			return api.EncodeConformance(conformance)
		},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := encode(2048)
			if err != nil {
				t.Fatal(err)
			}
			if name == "conformance" {
				var doc common.Conformance
				if json.Unmarshal(data, &doc) != nil || !reflect.DeepEqual(doc.ConformsTo, []string{geoJSONClass, coreClass}) {
					t.Fatalf("unexpected classes %s", data)
				}
			}
			want := string(data)
			data[0] = '!'
			for _, limit := range []int{0, len(data)} {
				if got, err := encode(limit); err != nil || string(got) != want {
					t.Fatalf("limit %d: %s %v", limit, got, err)
				}
			}
			for _, limit := range []int{-1, 1, len(data) - 1} {
				if got, err := encode(limit); err == nil || got != nil {
					t.Fatalf("limit %d: %s %v", limit, got, err)
				}
			}
		})
	}
	full.MetadataBudget = 0
	docs, err := api.EncodeDiscovery(full)
	if err != nil || len(docs.OpenAPI) == 0 || !strings.Contains(string(docs.Conformance), "ogcapi-common-1") || !strings.Contains(string(docs.LandingPage), base+"/api") {
		t.Fatalf("legacy discovery: %v", err)
	}
	landing.MaxDocumentBytes = 0
	landing.SelfTrailingSlash = true
	landing.Relations = []string{"self", "service-desc", "conformance", conformanceRelation, "data"}
	data, err := api.EncodeLandingPage(landing)
	if err != nil || string(data) != string(docs.LandingPage) {
		t.Fatalf("explicit legacy link profile: %s %v", data, err)
	}
}

func TestIndependentDiscoveryValidation(t *testing.T) {
	d := api.LandingPageDeclaration{Relations: []string{"self"}}
	for _, base := range []string{"", "/internal", "ftp://example.test", "https://:123", "https://user@example.test", "https://example.test/path?", "https://example.test/#", "https://example.test/x?query", "https://example.test/%XX"} {
		d.BaseURL = base
		if data, err := api.EncodeLandingPage(d); err == nil || data != nil {
			t.Fatalf("invalid base %q accepted", base)
		}
	}
	d.BaseURL = "https://example.test"
	for _, rels := range [][]string{nil, {"self", "self"}, {"private"}, {"../api"}} {
		d.Relations = rels
		if data, err := api.EncodeLandingPage(d); err == nil || data != nil {
			t.Fatalf("invalid relations %q accepted", rels)
		}
	}
	for _, classes := range [][]string{nil, {""}, {coreClass, "invalid"}, {"ftp://example.test"}, {"https://:123"}, {"https://user@example.test"}, {"https://example.test/a b"}, {"https://example.test/%XX"}} {
		if data, err := api.EncodeConformance(api.ConformanceDeclaration{ConformsTo: classes}); err == nil || data != nil {
			t.Fatalf("invalid classes %q accepted", classes)
		}
	}
}

func BenchmarkDiscoveryDocuments(b *testing.B) {
	const base = "https://example.test/a/b"
	classes := []string{coreClass, geoJSONClass}
	d := api.LandingPageDeclaration{BaseURL: base, Title: "Roads", Relations: []string{"self", "conformance", "data"}}
	b.Run("landing", func(b *testing.B) {
		for b.Loop() {
			if data, err := api.EncodeLandingPage(d); err != nil || len(data) == 0 {
				b.Fatal(err)
			}
		}
	})
	b.Run("conformance", func(b *testing.B) {
		for b.Loop() {
			if data, err := api.EncodeConformance(api.ConformanceDeclaration{ConformsTo: classes}); err != nil || len(data) == 0 {
				b.Fatal(err)
			}
		}
	})
	b.Run("full", func(b *testing.B) {
		for b.Loop() {
			if docs, err := api.EncodeDiscovery(api.Catalog{BaseURL: base, Title: d.Title, ConformsTo: classes}); err != nil || len(docs.OpenAPI) == 0 {
				b.Fatal(err)
			}
		}
	})
}
