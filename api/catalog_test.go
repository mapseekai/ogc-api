package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/coverages"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/maps"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/processes"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/tiles"
)

func TestProviderDirectoryConstraints(t *testing.T) {
	provider := directoryProvider{}
	if _, err := api.NewSnapshot(directoryCatalog(provider, "same", "same")); err == nil {
		t.Fatal("duplicate registration accepted")
	}
	c := directoryCatalog(provider, "roads", "buildings")
	for i := range c.Collections {
		c.Collections[i].Metadata.Description = strings.Repeat("x", 4096)
	}
	c.MetadataBudget = 8192
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("discarded descriptions were not charged to the cumulative metadata budget")
	}
	c.MetadataBudget = 0
	e := engine(t, c, 1)
	for path, want := range map[string]int{"/collections/roads": 404, "/collections/roads/items/one": 200, "/api": 200} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc" + path})
		if status != want || path == "/api" && !strings.Contains(string(data), "/collections/{collectionId}/items") {
			t.Fatalf("%s: %d %.120s", path, status, data)
		}
	}
}

func TestCoverageDocumentOwnership(t *testing.T) {
	raw := `{ "title" : "<` + strings.Repeat("a", 32768) + `>" }`
	svc := &coverages.Service{Formats: []string{common.JSON}, Reader: coverages.ReaderFunc(func(context.Context, coverages.Request) (response.Payload, error) { return response.Payload{}, nil }), DomainSet: json.RawMessage(raw), RangeType: json.RawMessage(raw), Schema: json.RawMessage(raw)}
	prepared, err := svc.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Collections[0].Coverage = svc
	c.MetadataBudget = 3 * len(raw)
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("metadata budget not charged")
	}
	c.MetadataBudget = 0
	e := engine(t, c, 1)
	svc.DomainSet[0], svc.RangeType[0], svc.Schema[0] = 'x', 'x', 'x'
	if string(prepared.DomainSet) != raw || string(prepared.RangeType) != raw || string(prepared.Schema) != raw {
		t.Fatal("Prepare did not detach original input")
	}
	want, err := json.Marshal(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, openAPI, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/api"})
	for _, tc := range []struct{ suffix, media string }{
		{"/coverage/domainset", common.JSON}, {"/coverage/rangetype", common.JSON}, {"/schema", "application/schema+json"},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			in := api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads" + tc.suffix}
			status, data, headers := read(t, e, in)
			if status != 200 || string(data) != string(want) || headers["Content-Type"] != tc.media || headers["ETag"] == "" {
				t.Fatalf("metadata %d %v, bytes=%d", status, headers, len(data))
			}
			if !strings.Contains(string(openAPI), `"/collections/{collectionId}`+tc.suffix+`"`) {
				t.Fatal("missing discovery path")
			}
			in.IfNoneMatch = headers["ETag"]
			if status, _, _ := read(t, e, in); status != 304 {
				t.Fatal(status)
			}
		})
	}
}

func TestProviderDirectoryStorage(t *testing.T) {
	const count = 32
	ids := make([]string, count)
	for i := range ids {
		ids[i] = fmt.Sprintf("c%d", i)
	}
	allocations := func(provider api.CollectionMetadataProvider) float64 {
		c := directoryCatalog(provider, ids...)
		return testing.AllocsPerRun(5, func() { mustDirectorySnapshot(t, c) })
	}
	static, lazy := allocations(nil), allocations(directoryProvider{})
	if static-lazy < count {
		t.Fatalf("expected to skip per-collection validators: static %.0f, provider %.0f", static, lazy)
	}
}

func TestCatalogBaseURLQueryDelimiter(t *testing.T) {
	for _, base := range []string{"https://example.test/ogc?", "https://example.test/ogc", "https://example.test/ogc/", "https://example.test/a%3Fb"} {
		t.Run(base, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.BaseURL = base
			docs, err := api.EncodeDiscovery(c)
			landing, independentErr := api.EncodeLandingPage(api.LandingPageDeclaration{BaseURL: base, Title: c.Title, Relations: []string{"data"}})
			if strings.HasSuffix(base, "?") {
				if err == nil || independentErr == nil {
					t.Fatalf("empty query accepted: catalog %v, independent %v", err, independentErr)
				}
				return
			}
			want := strings.TrimSuffix(base, "/") + "/collections"
			if err != nil || independentErr != nil || !strings.Contains(string(docs.LandingPage), want) || !strings.Contains(string(landing), want) {
				t.Fatal(err, independentErr, string(docs.LandingPage), string(landing))
			}
		})
	}
}

func TestCollectionPagingPolicyIsCopiedAndValidated(t *testing.T) {
	c := directoryCatalog(nil, "a", "b", "c")
	e := engine(t, c, 1)
	c.CollectionPaging.DefaultLimit = 1
	c.CollectionPaging.MaxLimit = 1
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: "limit=2"})
	var page directoryDocument
	if status != 200 || json.Unmarshal(data, &page) != nil || len(page.Collections) != 2 {
		t.Fatal("caller mutated published paging policy", status, string(data))
	}
	c.CollectionPaging = &api.CollectionPaging{}
	e = engine(t, c, 1)
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: "limit=100&offset=0"})
	if status != 200 || json.Unmarshal(data, &page) != nil || len(page.Collections) != 3 {
		t.Fatal("zero paging limits did not select defaults", status, string(data))
	}
	c.CollectionPaging = &api.CollectionPaging{DefaultLimit: 3, MaxLimit: 2}
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("inverted directory limits accepted")
	}
}

func TestSnapshotRejectsUnroutableMatrixID(t *testing.T) {
	for _, id := range []string{".", "..", "bad\n"} {
		t.Run(fmt.Sprintf("invalid_%q", id), func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.MatrixSets[0].Matrices[0].ID = id
			snapshot, err := api.NewSnapshot(c)
			if err == nil {
				t.Errorf("snapshot accepted matrix ID %q that resourcePath rejects (snapshot nonnil=%v)", id, snapshot != nil)
			}

		})
	}
}

func TestDeploymentConformanceAssertions(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	class := "http://www.opengis.net/spec/ogcapi-processes-1/1.0/conf/core"
	c.ConformsTo = []string{class, class}
	e := engine(t, c, 1)
	c.ConformsTo[0] = "mutated"
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	if status != 200 || strings.Count(string(data), class) != 1 {
		t.Fatalf("assertion not copied or deduplicated: %s", data)
	}
	for _, uri := range []string{"", "relative", "https://user:password@example.invalid", "http://example.invalid/bad\n"} {
		c.ConformsTo = []string{uri}
		if _, err := api.NewSnapshot(c); err == nil {
			t.Fatalf("invalid class URI accepted: %q", uri)
		}
	}
}

func TestPublishedIdentifiersRoundTrip(t *testing.T) {
	for _, id := range []string{"L00", "10m", "中文/网格+20", "literal%2Fname"} {
		t.Run("valid_"+id, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Collections[0].Metadata.ID = id
			c.MatrixSets[0].ID = id
			c.MatrixSets[0].Matrices[0].ID = id
			c.Collections[0].Tiles[0].MatrixSetID = id
			e := engine(t, c, 1)
			escaped := url.PathEscape(id)
			status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/" + escaped + "/tiles/" + escaped + "/" + escaped + "/0/0"})
			if status != 200 || string(data) != "tile" {
				t.Fatalf("id %q did not round-trip: %d %s", id, status, data)
			}

		})
	}
	for _, id := range []string{"", ".", "..", "bad\n", "bad\t", "bad\x7f", "\xff"} {
		t.Run(fmt.Sprintf("invalid_%q", id), func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Collections[0].Metadata.ID = id
			if _, err := api.NewSnapshot(c); err == nil {
				t.Errorf("accepted unroutable collection %q", id)
			}

		})
	}
}

func TestMetadataAndProcessDescriptionBudgets(t *testing.T) {
	large := strings.Repeat("x", 4<<20)
	for _, field := range []string{"title", "collection", "process", "coverage"} {
		t.Run(field, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.MetadataBudget = 1024
			switch field {
			case "title":
				c.Title = large
			case "collection":
				c.Collections[0].Metadata.Description = large
			case "process":
				s := echoProcess()
				s.Description.Description = large
				c.Processes = []processes.Service{s}
			case "coverage":
				c.Collections[0].Coverage = &coverages.Service{Formats: []string{common.JSON}, DomainSet: json.RawMessage(`{"label":"` + large + `"}`), RangeType: json.RawMessage(`{"type":"DataRecord"}`), Reader: coverages.ReaderFunc(func(context.Context, coverages.Request) (response.Payload, error) {
					t.Fatal("publication read coverage data")
					return response.Payload{}, nil
				})}
			}
			if _, err := api.NewSnapshot(c); err == nil {
				t.Fatal("metadata budget ignored", field)
			}

		})
	}
}

func TestMetadataConditionalAndIsolation(t *testing.T) {
	p := &memoryFeatures{}
	c := catalog(p, tileReader("tile"))
	c.Collections[0].Metadata.Links = []common.Link{{Rel: "about", Href: "https://example.test/original"}}
	e := engine(t, c, 1)
	c.Collections[0].Metadata.Title = "mutated"
	c.Collections[0].Metadata.Links[0].Href = "https://example.test/mutated"
	c.MatrixSets[0].Matrices[0].ID = "wrong"
	_, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads"})
	if strings.Contains(string(data), "mutated") || !strings.Contains(string(data), "https://example.test/original") {
		t.Fatal("metadata alias")
	}
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads", IfNoneMatch: "W/" + headers["ETag"]})
	if status != 304 || len(data) != 0 {
		t.Fatal(status, string(data))
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0"})
	if status != 200 {
		t.Fatal(status)
	}
}

func TestAtomicReplacementAndParallelReads(t *testing.T) {
	p := &memoryFeatures{}
	a, err := api.NewSnapshot(catalog(p, tileReader("A")))
	if err != nil {
		t.Fatal(err)
	}
	b, err := api.NewSnapshot(catalog(p, tileReader("B")))
	if err != nil {
		t.Fatal(err)
	}
	var current api.AtomicCatalog
	if err := current.Publish(a); err != nil {
		t.Fatal(err)
	}
	e, err := api.New(api.Config{Catalog: current.Load, MaxConcurrent: 128})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				plan, err := e.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0"})
				if err != nil {
					t.Error(err)
					return
				}
				data, err := io.ReadAll(plan.Body)
				finish := plan.Finish(int64(len(data)), err)
				if plan.Status != 200 || (string(data) != "A" && string(data) != "B") || finish != nil {
					t.Errorf("bad replacement response: %d %s %v", plan.Status, data, finish)
					return
				}
			}
		}()
	}
	for range 500 {
		if err := current.Publish(b); err != nil {
			t.Fatal(err)
		}
		if err := current.Publish(a); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestCommonAndFeaturesDiscoveryRelations(t *testing.T) {
	e := engine(t, catalog(&memoryFeatures{}, tileReader("tile")), 8)
	_, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/"})
	var root common.LandingPage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	relations := make(map[string]bool)
	for _, link := range root.Links {
		relations[link.Rel] = true
	}
	// Common1.0 uses the OGC URI; Features1.0 retains the earlier short relation.
	for _, relation := range []string{"service-desc", "conformance", "http://www.opengis.net/def/rel/ogc/1.0/conformance", "data"} {
		if !relations[relation] {
			t.Fatal("missing standard discovery relation", relation)
		}
	}
	_, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	var conformance common.Conformance
	if err := json.Unmarshal(data, &conformance); err != nil {
		t.Fatal(err)
	}
	classes := make(map[string]bool)
	for _, class := range conformance.ConformsTo {
		classes[class] = true
	}
	if !classes["http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/landing-page"] || classes["http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/landingPage"] {
		t.Fatal("invalid Common landing-page class URI")
	}
	if classes["http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/oas30"] {
		t.Fatal("incomplete OAS class advertised")
	}
}

func TestInFlightResponseKeepsOriginalBackend(t *testing.T) {
	first, err := api.NewSnapshot(catalog(&memoryFeatures{}, tileReader("old")))
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.NewSnapshot(catalog(&memoryFeatures{}, tileReader("new")))
	if err != nil {
		t.Fatal(err)
	}
	var publication api.AtomicCatalog
	if err := publication.Publish(first); err != nil {
		t.Fatal(err)
	}
	e, err := api.New(api.Config{Catalog: publication.Load})
	if err != nil {
		t.Fatal(err)
	}
	input := api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0"}
	retained, err := e.Handle(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := publication.Publish(second); err != nil {
		t.Fatal(err)
	}
	status, data, _ := read(t, e, input)
	if status != 200 || string(data) != "new" {
		t.Fatal(status, string(data))
	}
	old, err := io.ReadAll(retained.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := retained.Finish(int64(len(old)), nil); err != nil {
		t.Fatal(err)
	}
	if string(old) != "old" {
		t.Fatal("in-flight response switched backends")
	}
}

func TestDefaultMapBoundsAtPublication(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bbox  []float64
		valid bool
	}{
		{"zero width", []float64{0, 0, 0, 1}, false},
		{"zero height", []float64{0, 0, 1, 0}, false},
		{"default", nil, true},
		{"date line", []float64{170, 0, -170, 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			service := maps.Service{DefaultBBox: tc.bbox, Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
				return maps.Result{Content: response.Bytes("image/png", []byte("map")), Width: r.Width, Height: r.Height, CRS: r.CRS, BBox: r.BBox}, nil
			})}
			c.Collections[0].Map = &service
			if !tc.valid {
				if _, err := api.NewSnapshot(c); err == nil {
					t.Error("invalid collection map published")
				}
				collection := service
				collection.DefaultBBox = nil
				c.Collections[0].Map, c.Map = &collection, &service
				if _, err := api.NewSnapshot(c); err == nil {
					t.Error("invalid dataset map published")
				}
				return
			}
			c.Map = &service
			e := engine(t, c, 1)
			for _, path := range []string{"/ogc/map", "/ogc/collections/roads/map"} {
				if status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path}); status != 200 {
					t.Fatal(path, status, string(data))
				}
			}
		})
	}
}

func TestDatasetMapPublicationBoundaries(t *testing.T) {
	service := maps.Service{Formats: []string{"image/png"}, Limits: owscore.Limits{MaxLayers: 1}, Renderer: maps.RendererFunc(func(context.Context, maps.Request) (maps.Result, error) {
		t.Fatal("publication invoked renderer")
		return maps.Result{}, nil
	})}
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Map = &service
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("dataset map without collection maps was published")
	}
	c.Collections[0].Map = &service
	snapshot, err := api.NewSnapshot(c)
	if err != nil {
		t.Fatal(err)
	}
	service.DefaultBBox = []float64{-1, -1, 1, 1}
	service.Formats[0] = "image/jpeg"
	e, err := api.New(api.Config{Catalog: api.Static(snapshot)})
	if err != nil {
		t.Fatal(err)
	}
	_, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/"})
	if strings.Contains(string(data), "image/jpeg") || !strings.Contains(string(data), "image/png") {
		t.Fatal("dataset publication shares mutable service metadata", string(data))
	}
	c.Collections = append(c.Collections, api.Collection{Metadata: common.Collection{ID: "other"}, Map: &service})
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("dataset default selection exceeded layer limit")
	}
}

func TestFeatureQueryablesDiscoveryAndSnapshotOwnership(t *testing.T) {
	reader := &retainedFilterReader{}
	c := filterCatalog(reader)
	c.Collections[0].Features.Options.Filter.Languages = []cql2.Language{cql2.Text, cql2.JSON}
	e := engine(t, c, 16)
	status, original, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables", Accept: "application/schema+json"})
	if status != 200 || headers["Content-Type"] != "application/schema+json" {
		t.Fatal(status, headers)
	}
	var schema struct {
		Schema               string `json:"$schema"`
		ID                   string `json:"$id"`
		Type                 string
		AdditionalProperties bool
		Properties           map[string]map[string]any
		Operators            []cql2.Operator `json:"x-ogc-filter-operators"`
	}
	if err := json.Unmarshal(original, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Schema != "https://json-schema.org/draft/2020-12/schema" || schema.ID != "https://example.test/ogc/collections/roads/queryables" || schema.Type != "object" || schema.AdditionalProperties || schema.Properties["count"]["type"] != "integer" || schema.Properties["observed"]["format"] != "date-time" || schema.Properties["geom"]["type"] != nil || schema.Properties["geom"]["format"] != "geometry-linestring" {
		t.Fatal(string(original))
	}
	policy := c.Collections[0].Features.Options.Filter
	policy.Queryables["name"] = features.Queryable{Type: cql2.Number}
	policy.Operators[0] = cql2.Like
	policy.Languages[0] = "sql"
	c.Collections[0].Features.Options.FilterProperties[0] = "mutated"
	status, after, afterHeaders := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables", Accept: "application/schema+json"})
	if status != 200 || string(after) != string(original) || afterHeaders["ETag"] != headers["ETag"] {
		t.Fatal("snapshot metadata changed")
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/items", RawQuery: url.Values{"filter": {`S_INTERSECTS(geom,POINT(1 2)) AND name='x'`}}.Encode()})
	if status != 200 {
		t.Fatal("snapshot parser policy changed", status)
	}
	status, body, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads"})
	if status != 200 || !strings.Contains(string(body), `http://www.opengis.net/def/rel/ogc/1.0/queryables`) || !strings.Contains(string(body), `application/schema+json`) {
		t.Fatal(status, string(body))
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables", IfNoneMatch: headers["ETag"]})
	if status != 304 {
		t.Fatal("queryables cache missing", status)
	}
	for _, input := range []api.Input{
		{Method: "GET", EscapedPath: "/ogc/collections/missing/queryables"},
		{Method: "POST", EscapedPath: "/ogc/collections/roads/queryables"},
		{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables", RawQuery: "filter=true"},
		{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables", Accept: "text/xml"},
	} {
		status, _, _ := read(t, e, input)
		if status < 400 {
			t.Fatal("invalid metadata request accepted", input, status)
		}
	}
	legacy := engine(t, catalog(&memoryFeatures{}, tileReader("tile")), 16)
	status, _, _ = read(t, legacy, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/queryables"})
	if status != 404 {
		t.Fatal("queryables published without a declaration", status)
	}
}

func TestFeatureFilterConformanceRemainsDeploymentAssertion(t *testing.T) {
	c := filterCatalog(&retainedFilterReader{})
	e := engine(t, c, 8)
	_, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	if strings.Contains(string(data), "ogcapi-features-3") || strings.Contains(string(data), "/spec/cql2/") {
		t.Fatal("parser capability was advertised as backend conformance", string(data))
	}
	classes := []string{"http://www.opengis.net/spec/ogcapi-features-3/1.0/conf/queryables", "http://www.opengis.net/spec/ogcapi-features-3/1.0/conf/filter", "http://www.opengis.net/spec/ogcapi-features-3/1.0/conf/features-filter", "http://www.opengis.net/spec/cql2/1.0/conf/basic-cql2"}
	c.ConformsTo = classes
	e = engine(t, c, 8)
	_, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	for _, class := range classes {
		if !strings.Contains(string(data), class) {
			t.Fatal("deployment assertion missing", class)
		}
	}
}

func TestPart2MetadataOwnershipAndConformanceAssertion(t *testing.T) {
	c := part2Catalog(&crsFeatureReader{})
	epoch := 2020.125
	c.Collections[0].Metadata.StorageCRSCoordinateEpoch = &epoch
	e := engine(t, c, 16)
	epoch = 1900
	c.Collections[0].Features.Options.CRS.Supported[0].URI = "mutated"
	for _, path := range []string{"/ogc/collections", "/ogc/collections/roads"} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path})
		var metadata common.Collection
		if path == "/ogc/collections" {
			var list common.Collections
			if err := json.Unmarshal(data, &list); err != nil || len(list.Collections) != 1 {
				t.Fatal(err, string(data))
			}
			metadata = list.Collections[0]
		} else if err := json.Unmarshal(data, &metadata); err != nil {
			t.Fatal(err)
		}
		if status != 200 || len(metadata.CRS) != 5 || metadata.CRS[0] != apiEPSG3857 || metadata.StorageCRS != apiEPSG3857 || metadata.StorageCRSCoordinateEpoch == nil || *metadata.StorageCRSCoordinateEpoch != 2020.125 {
			t.Fatal("mutable publication input leaked", metadata, status)
		}
	}
	_, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	if strings.Contains(string(data), features.CRSConformance) {
		t.Fatal("a CRS parser automatically claimed server conformance")
	}
	c = part2Catalog(&crsFeatureReader{})
	c.ConformsTo = []string{features.CRSConformance}
	e = engine(t, c, 16)
	_, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	if !strings.Contains(string(data), features.CRSConformance) {
		t.Fatal("explicit verified deployment assertion lost")
	}
}

func TestPart2MetadataRejectsUnsupportedDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*api.Catalog)
	}{
		{"metadata_mismatch", func(c *api.Catalog) { c.Collections[0].Metadata.CRS = []string{common.CRS84} }},
		{"global_pointer_not_advertised", func(c *api.Catalog) { c.Collections[0].Metadata.CRS = []string{"#/crs"} }},
		{"storage_unsupported", func(c *api.Catalog) { c.Collections[0].Metadata.StorageCRS = "urn:example:unknown" }},
		{"epoch_without_storage", func(c *api.Catalog) {
			c.Collections[0].Metadata.StorageCRS = ""
			epoch := 2020.0
			c.Collections[0].Metadata.StorageCRSCoordinateEpoch = &epoch
		}},
		{"nonfinite_epoch", func(c *api.Catalog) {
			epoch := math.NaN()
			c.Collections[0].Metadata.StorageCRSCoordinateEpoch = &epoch
		}},
		{"missing_standard_default", func(c *api.Catalog) {
			c.Collections[0].Features.Options.CRS.Supported = []common.CRS{part2CRS(apiEPSG3857)}
		}},
		{"false_axes", func(c *api.Catalog) { c.Collections[0].Features.Options.CRS.Supported[3].AxisOrder = common.XY }},
		{"filter_not_supported", func(c *api.Catalog) {
			c.Collections[0].Features.Options.CRS.Supported = []common.CRS{part2CRS(common.CRS84), part2CRS(apiEPSG3857)}
		}},
		{"nondefault_discovery_extent", func(c *api.Catalog) {
			c.Collections[0].Metadata.Extent = &common.Extent{Spatial: &common.SpatialExtent{CRS: apiEPSG3857, BBox: [][]float64{{0, 0, 1000000, 1000000}}}}
		}},
		{"extent_dimension", func(c *api.Catalog) {
			c.Collections[0].Metadata.Extent = &common.Extent{Spatial: &common.SpatialExtent{CRS: common.CRS84h, BBox: [][]float64{{0, 0, 1, 1}}}}
		}},
		{"assertion_requires_policy", func(c *api.Catalog) {
			c.Collections[0].Features.Options.CRS = nil
			c.Collections[0].Features.Options.Filter.AdditionalCRS = nil
			c.ConformsTo = []string{features.CRSConformance}
		}},
		{"assertion_requires_reader", func(c *api.Catalog) {
			c.Collections[0].Features = nil
			c.ConformsTo = []string{features.CRSConformance}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := part2Catalog(&crsFeatureReader{})
			tc.change(&c)
			if _, err := api.NewSnapshot(c); err == nil {
				t.Fatal("inconsistent metadata or capability accepted")
			}
		})
	}
}

func TestFeatureCRS84hWrappedExtentRoundTripAndValidation(t *testing.T) {
	valid := []float64{170, -10, -100, -170, 10, 100}
	for _, uri := range []string{"", common.CRS84h} {
		c := part2Catalog(&crsFeatureReader{})
		bbox := append([]float64(nil), valid...)
		c.Collections[0].Metadata.Extent = &common.Extent{Spatial: &common.SpatialExtent{CRS: uri, BBox: [][]float64{bbox}}}
		e := engine(t, c, 16)
		bbox[0] = 0
		for _, path := range []string{"/ogc/collections", "/ogc/collections/roads"} {
			status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path})
			var metadata common.Collection
			if path == "/ogc/collections" {
				var list common.Collections
				if err := json.Unmarshal(data, &list); err != nil || len(list.Collections) != 1 {
					t.Fatal(err, string(data))
				}
				metadata = list.Collections[0]
			} else if err := json.Unmarshal(data, &metadata); err != nil {
				t.Fatal(err)
			}
			if status != 200 || metadata.Extent == nil || metadata.Extent.Spatial == nil || metadata.Extent.Spatial.CRS != uri || len(metadata.Extent.Spatial.BBox) != 1 {
				t.Fatal(status, metadata)
			}
			actual := metadata.Extent.Spatial.BBox[0]
			if len(actual) != 6 {
				t.Fatal("3D extent dimension changed", actual)
			}
			for i, coordinate := range valid {
				if actual[i] != coordinate {
					t.Fatal("native wrapped extent changed or aliased publication", actual, valid)
				}
			}
		}
	}
	for _, bbox := range [][]float64{
		{170, -91, -100, -170, 10, 100},
		{170, 10, -100, -170, -10, 100},
		{170, -10, 100, -170, 10, -100},
		{170, -10, -170, 10},
		{181, -10, -100, -170, 10, 100},
		{170, -10, math.Inf(1), -170, 10, 100},
	} {
		c := part2Catalog(&crsFeatureReader{})
		c.Collections[0].Metadata.Extent = &common.Extent{Spatial: &common.SpatialExtent{CRS: common.CRS84h, BBox: [][]float64{bbox}}}
		if _, err := api.NewSnapshot(c); err == nil {
			t.Fatal("invalid latitude/height/dimension accepted", bbox)
		}
	}
}

func TestMapCRSMetadataDoesNotEnableLegacyFeatureCRS(t *testing.T) {
	for _, withFeatures := range []bool{false, true} {
		for _, defaultCRS := range []string{common.CRS84, apiEPSG3857} {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			if !withFeatures {
				c.Collections[0].Features = nil
			}
			c.Collections[0].Map = &maps.Service{CRS: []string{common.CRS84, apiEPSG3857}, DefaultCRS: defaultCRS, Formats: []string{"image/png"},
				Renderer: maps.RendererFunc(func(_ context.Context, request maps.Request) (maps.Result, error) {
					return maps.Result{Content: response.Bytes(request.Format, []byte("map")), Width: request.Width, Height: request.Height, BBox: request.BBox, CRS: request.CRS}, nil
				})}
			e := engine(t, c, 16)
			for _, path := range []string{"/ogc/collections", "/ogc/collections/roads"} {
				status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path})
				var metadata common.Collection
				if path == "/ogc/collections" {
					var list common.Collections
					if err := json.Unmarshal(data, &list); err != nil || len(list.Collections) != 1 {
						t.Fatal(err, string(data))
					}
					metadata = list.Collections[0]
				} else if err := json.Unmarshal(data, &metadata); err != nil {
					t.Fatal(err)
				}
				if status != 200 {
					t.Fatal(status, string(data))
				}
				if withFeatures {
					if len(metadata.CRS) != 1 || metadata.CRS[0] != common.CRS84 || metadata.StorageCRS != "" {
						t.Fatal("map capabilities leaked into legacy feature metadata", metadata)
					}
				} else if len(metadata.CRS) != 2 || metadata.CRS[1] != apiEPSG3857 || defaultCRS == apiEPSG3857 && metadata.StorageCRS != apiEPSG3857 {
					t.Fatal("map-only metadata behavior changed", metadata)
				}
			}
			if withFeatures {
				status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/items", RawQuery: "crs=" + url.QueryEscape(apiEPSG3857)})
				if status != 400 {
					t.Fatal("map support implicitly enabled Features Part 2", status)
				}
				status, _, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/items"})
				if status != 200 || headers["Content-Crs"] != "" {
					t.Fatal("legacy no-CRS request changed", status, headers)
				}
			}
			status, _, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", RawQuery: "crs=" + url.QueryEscape(apiEPSG3857)})
			if status != 200 || headers["Content-Crs"] != "<"+apiEPSG3857+">" {
				t.Fatal("independent map CRS request changed", status, headers)
			}
		}
	}
}

func BenchmarkResolvedDirectoryGrids(b *testing.B) {
	for _, size := range []int{1, 64} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			m := c.MatrixSets[0].Matrices[0]
			c.MatrixSets[0].Matrices = nil
			for i := range size {
				m.ID = fmt.Sprintf("L%02d", i)
				c.MatrixSets[0].Matrices = append(c.MatrixSets[0].Matrices, m)
			}
			resource := c.Collections[0]
			resource.Features = nil
			c.Collections = nil
			c.CollectionPaging = &api.CollectionPaging{Provider: directoryProvider{list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
				return api.CollectionPage{Collections: []common.Collection{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}}, nil
			}}}
			c.ResolveCollection = func(_ context.Context, _, id string) (api.Collection, error) {
				res := resource
				res.Metadata.ID = id
				return res, nil
			}
			e := engine(b, c, 1)
			in := api.Input{Method: "GET", EscapedPath: "/ogc/collections"}
			b.ReportAllocs()
			for b.Loop() {
				if st, data, _ := read(b, e, in); st != 200 || !strings.Contains(string(data), "tiles") {
					b.Fatal(st, string(data))
				}
			}
		})
	}
}

func BenchmarkSnapshotDirectory(b *testing.B) {
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = fmt.Sprintf("c%d", i)
	}
	for _, tc := range []struct {
		name     string
		provider api.CollectionMetadataProvider
	}{{"static", nil}, {"provider", directoryProvider{}}} {
		b.Run(tc.name, func(b *testing.B) {
			c := directoryCatalog(tc.provider, ids...)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := api.NewSnapshot(c); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func catalog(p *memoryFeatures, tile tiles.Reader) api.Catalog {
	return api.Catalog{Title: "test", BaseURL: "https://example.test/ogc", Collections: []api.Collection{{Metadata: common.Collection{ID: "roads", Title: "Roads"}, Features: &features.Service{Reader: p}, Tiles: []tiles.Service{{MatrixSetID: "local", DataType: "vector", Formats: []string{"application/vnd.mapbox-vector-tile"}, Reader: tile}}}},
		MatrixSets: []tiles.MatrixSet{{ID: "local", CRS: common.CRS84, Matrices: []tiles.Matrix{{ID: "L00", ScaleDenominator: 1, CellSize: 1, PointOfOrigin: [2]float64{-180, 90}, TileWidth: 512, TileHeight: 256, MatrixWidth: 2, MatrixHeight: 1}}}}}
}
