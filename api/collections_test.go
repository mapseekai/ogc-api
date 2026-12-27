package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/response"
)

func TestResolvedDocumentNegotiation(t *testing.T) {
	c := filterCatalog(&memoryFeatures{})
	res := c.Collections[0]
	c.Collections = nil
	var calls int
	c.CollectionPaging = &api.CollectionPaging{Provider: directoryProvider{}}
	c.ResolveCollection = func(context.Context, string, string) (api.Collection, error) { calls++; return res, nil }
	e := engine(t, c, 1)
	for _, tc := range []struct {
		method, accept, query, media string
		status                       int
	}{
		{"GET", "application/schema+json", "", "application/schema+json", 200},
		{"HEAD", common.JSON, "", common.JSON, 200},
		{"GET", "text/plain", "", "", 406},
		{"GET", common.JSON, "unknown=1", "", 400},
		{"POST", common.JSON, "", "", 405},
	} {
		t.Run(tc.method+tc.accept+tc.query, func(t *testing.T) {
			calls = 0
			status, _, h := read(t, e, api.Input{Method: tc.method, EscapedPath: "/ogc/collections/roads/queryables", Accept: tc.accept, RawQuery: tc.query})
			if status != tc.status || status != 200 && calls != 0 || status == 200 && (calls != 1 || h["Content-Type"] != tc.media || h["ETag"] == "" || !strings.Contains(h["Vary"], "Accept")) {
				t.Fatal(status, calls, h)
			}
		})
	}
}

func TestStandaloneCollectionDocumentsMatchEngine(t *testing.T) {
	const id = "a/b"
	catalog := directoryCatalog(nil, id, "next")
	e := engine(t, catalog, 1)
	opts := api.CollectionDocumentOptions{BaseURL: catalog.BaseURL}
	metadata := common.Collection{ID: id, ItemType: "feature"}
	single, err := api.EncodeCollection(metadata, opts)
	if err != nil {
		t.Fatal(err)
	}
	status, want, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/a%2Fb"})
	if status != 200 || string(single) != string(want) {
		t.Fatalf("description: %d, %s, want %s", status, single, want)
	}

	next, matched := uint64(1), uint64(2)
	opts.PageFormat = "json"
	page, err := api.EncodeCollectionPage(api.CollectionPage{Collections: []common.Collection{metadata}, NextOffset: &next, NumberMatched: &matched},
		api.CollectionQuery{Limit: 1}, opts)
	if err != nil {
		t.Fatal(err)
	}
	status, want, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: "limit=1&offset=0&f=json"})
	if status != 200 || string(page) != string(want) {
		t.Fatalf("page: %d, %s, want %s", status, page, want)
	}
}

func TestStandaloneCollectionDocumentsUseAuthorizedPublicView(t *testing.T) {
	const group = "https://example.test/groups/east/ogc"
	const otherGroup = "https://example.test/groups/west/ogc"
	next, previous, zero := uint64(1), uint64(0), uint64(0)
	opts := api.CollectionDocumentOptions{BaseURL: group + "/", PreserveEmptyText: true}
	metadata := common.Collection{ID: "a/b%2F", ItemType: "feature", Links: []common.Link{
		{Href: otherGroup + "/collections/hidden", Rel: "self"},
		{Href: "https://public.example.test/about", Rel: "about"},
	}}
	single, err := api.EncodeCollection(metadata, opts)
	if err != nil {
		t.Fatal(err)
	}
	var collection common.Collection
	if err := json.Unmarshal(single, &collection); err != nil {
		t.Fatal(err)
	}
	wantLinks := []common.Link{
		metadata.Links[1],
		{Href: group + "/collections/a%2Fb%252F", Rel: "self", Type: common.JSON},
		{Href: group + "/collections", Rel: "parent", Type: common.JSON},
		{Href: group + "/collections/a%2Fb%252F/items", Rel: "items", Type: common.GeoJSON},
	}
	if !reflect.DeepEqual(collection.Links, wantLinks) || collection.ID != metadata.ID || !strings.Contains(string(single), `"title":""`) || !strings.Contains(string(single), `"description":""`) {
		t.Fatal("unexpected public metadata", string(single))
	}
	if metadata.Links[0].Href != otherGroup+"/collections/hidden" || strings.Contains(string(single), "hidden") {
		t.Fatal("source changed or stale routing links leaked", string(single), metadata)
	}

	empty, err := api.EncodeCollectionPage(api.CollectionPage{NextOffset: &next, NumberMatched: &zero},
		api.CollectionQuery{Limit: 2}, api.CollectionDocumentOptions{BaseURL: otherGroup})
	if err != nil {
		t.Fatal(err)
	}
	var page directoryDocument
	if err := json.Unmarshal(empty, &page); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"collections":[]`) || page.NumberMatched == nil || *page.NumberMatched != 0 || !strings.Contains(string(empty), `"numberReturned":0`) {
		t.Fatal("empty page lost array or explicit counts", string(empty))
	}
	assertDirectoryLinks(t, page, "1", "")
	for _, link := range page.Links {
		if !strings.HasPrefix(link.Href, otherGroup+"/collections?") {
			t.Fatal("wrong publication base", link.Href)
		}
	}
	opts.OmitLinks = []string{"about", "self", "parent", "items", "next"}
	opts.OmitTitle = true
	opts.OmitNumberReturned = true
	opts.OmitNumberMatched = true
	next = 3
	filtered, err := api.EncodeCollectionPage(api.CollectionPage{
		Collections: []common.Collection{metadata}, NextOffset: &next, PreviousOffset: &previous, NumberMatched: &next,
	}, api.CollectionQuery{Limit: 2, Offset: 2}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(filtered, &page); err != nil {
		t.Fatal(err)
	}
	wantPrev := common.Link{Href: group + "/collections?limit=2&offset=0", Rel: "prev", Type: common.JSON}
	if !reflect.DeepEqual(page.Links, []common.Link{wantPrev}) || len(page.Collections) != 1 ||
		!strings.Contains(string(filtered), `"links":[]`) || strings.Contains(string(filtered), `"title"`) ||
		strings.Contains(string(filtered), `"numberMatched"`) || strings.Contains(string(filtered), `"numberReturned"`) {
		t.Fatal("unexpected optional fields", string(filtered))
	}
	paged, err := api.EncodeCollectionPage(api.CollectionPage{}, api.CollectionQuery{Limit: 1}, opts)
	if err != nil || !strings.Contains(string(paged), `"links":[]`) {
		t.Fatal("empty link list must be an array", string(paged), err)
	}
}

func TestStandaloneCollectionDocumentValidation(t *testing.T) {
	opts := api.CollectionDocumentOptions{BaseURL: "https://example.test/ogc"}
	zero, one := uint64(0), uint64(1)
	a := common.Collection{ID: "a"}
	query := api.CollectionQuery{Limit: 2, Offset: 1}
	for _, tc := range []struct {
		name string
		page api.CollectionPage
	}{
		{"duplicate ID", api.CollectionPage{Collections: []common.Collection{a, a}}},
		{"invalid ID", api.CollectionPage{Collections: []common.Collection{{ID: ".."}}}},
		{"not advancing", api.CollectionPage{NextOffset: &one}},
		{"not going backwards", api.CollectionPage{PreviousOffset: &one}},
		{"too many results", api.CollectionPage{Collections: []common.Collection{a, {ID: "b"}, {ID: "c"}}}},
		{"underreported count", api.CollectionPage{Collections: []common.Collection{a}, NumberMatched: &zero}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if data, err := api.EncodeCollectionPage(tc.page, query, opts); err == nil || data != nil {
				t.Fatalf("accepted invalid page: %s, %v", data, err)
			}
		})
	}
	opts.Limits.MaxDocumentBytes = 50
	if data, err := api.EncodeCollection(a, opts); err == nil || data != nil {
		t.Fatal("generated description exceeded budget", string(data), err)
	}
	if data, err := api.EncodeCollectionPage(api.CollectionPage{}, query, opts); err == nil || data != nil {
		t.Fatal("generated page exceeded budget", string(data), err)
	}
	opts.Limits = api.Limits{MaxQueryBytes: 8}
	if data, err := api.EncodeCollectionPage(api.CollectionPage{}, query, opts); err == nil || data != nil {
		t.Fatal("generated page link exceeded query budget", string(data), err)
	}
	opts.BaseURL += "?"
	if data, err := api.EncodeCollection(a, opts); err == nil || data != nil {
		t.Fatal("accepted query in publication URL", string(data), err)
	}
}

func TestStaticCollectionPaginationAndLegacyPolicy(t *testing.T) {
	catalog := directoryCatalog(nil, "a", "b", "c", "d")
	e := engine(t, catalog, 8)
	for _, tc := range []struct {
		query, next, previous string
		ids                   []string
	}{
		{"", "2", "", []string{"a", "b"}},
		{"offset=0&limit=2&f=json", "2", "", []string{"a", "b"}},
		{"offset=2&limit=2", "", "0", []string{"c", "d"}},
		{"offset=4&limit=2", "", "2", []string{}},
		{"offset=18446744073709551615&limit=2", "", "18446744073709551613", []string{}},
	} {
		status, data, headers := read(t, e, api.Input{Method: "GET", Scope: "scope-a", EscapedPath: "/ogc/collections", RawQuery: tc.query})
		var page directoryDocument
		if status != 200 || json.Unmarshal(data, &page) != nil || !reflect.DeepEqual(directoryIDs(page), tc.ids) || page.NumberMatched == nil || *page.NumberMatched != 4 || page.NumberReturned != uint64(len(tc.ids)) {
			t.Fatal(tc.query, status, string(data))
		}
		if headers["Cache-Control"] != "private, no-cache" || headers["ETag"] == "" {
			t.Fatal("unscoped page cache", headers)
		}
		assertDirectoryLinks(t, page, tc.next, tc.previous)
	}
	for _, query := range []string{"offset=-1", "offset=+1", "offset=18446744073709551616", "offset=", "offset=1&offset=1", "limit=0", "limit=5", "limit=-1", "limit=18446744073709551616", "limit=1&limit=2", "cursor=x", "filter=true", "token=long-lived-credential"} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: query})
		if status != 400 || strings.Contains(string(data), "long-lived-credential") {
			t.Fatal("invalid/credential parameter accepted or reflected", query, status, string(data))
		}
	}
	empty := engine(t, directoryCatalog(nil), 1)
	status, data, _ := read(t, empty, api.Input{Method: "GET", EscapedPath: "/ogc/collections"})
	if status != 200 || !strings.Contains(string(data), `"collections":[]`) || strings.Contains(string(data), `"rel":"next"`) {
		t.Fatal("empty directory has a false continuation", status, string(data))
	}
	catalog.CollectionPaging = nil
	legacy := engine(t, catalog, 1)
	for _, query := range []string{"offset=0", "limit=2"} {
		status, _, _ := read(t, legacy, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: query})
		if status != 400 {
			t.Fatal("directory pagination enabled implicitly", query, status)
		}
	}
	status, data, _ = read(t, legacy, api.Input{Method: "GET", EscapedPath: "/ogc/collections"})
	if status != 200 || strings.Contains(string(data), "numberReturned") {
		t.Fatal("legacy representation changed", status, string(data))
	}
}

func TestPagedMetadataProviderScopeRoutingAndEmptyProgress(t *testing.T) {
	var listCalls, getCalls, catalogCalls atomic.Int64
	provider := directoryProvider{
		list: func(ctx context.Context, scope string, query api.CollectionQuery) (api.CollectionPage, error) {
			listCalls.Add(1)
			if err := ctx.Err(); err != nil {
				return api.CollectionPage{}, err
			}
			// A public scan position, not a hidden-row total or credential. This
			// first permission-filtered page is empty but has a real continuation.
			next := query.Offset + 1
			if query.Offset == 0 {
				return api.CollectionPage{NextOffset: &next}, nil
			}
			id := "b"
			if scope == "a" {
				id = "a"
				if query.Offset > 1 {
					id = "c"
				}
			}
			page := api.CollectionPage{Collections: []common.Collection{{ID: id, Title: scope + "-" + id}}}
			if scope == "a" && query.Offset == 1 {
				page.NextOffset = &next
			}
			return page, nil
		},
		get: func(_ context.Context, scope, id string) (common.Collection, error) {
			getCalls.Add(1)
			return common.Collection{ID: id, Title: scope + "-" + id}, nil
		},
	}
	a, err := api.NewSnapshot(directoryCatalog(provider, "a", "c"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := api.NewSnapshot(directoryCatalog(provider, "b"))
	if err != nil {
		t.Fatal(err)
	}
	var revoked atomic.Bool
	e, err := api.New(api.Config{Catalog: func(_ context.Context, scope string) (*api.Snapshot, error) {
		catalogCalls.Add(1)
		if revoked.Load() {
			return nil, common.ErrForbidden
		}
		if scope == "a" {
			return a, nil
		}
		return b, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	position := "0"
	got := []string{}
	for requests := 0; ; requests++ {
		if requests >= 3 {
			t.Fatal("permission-filtered page failed to advance/terminate")
		}
		status, data, _ := read(t, e, api.Input{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections", RawQuery: "limit=1&offset=" + position + "&f=json"})
		var page directoryDocument
		if status != 200 || json.Unmarshal(data, &page) != nil || page.NumberMatched != nil || strings.Contains(string(data), "b-b") {
			t.Fatal(status, string(data))
		}
		got = append(got, directoryIDs(page)...)
		next := ""
		for _, link := range page.Links {
			parsed, err := url.Parse(link.Href)
			if err != nil || parsed.Query().Get("f") != "json" || parsed.Query().Get("limit") != "1" || parsed.Query().Get("scope") != "" {
				t.Fatal("lost page selectors or exposed scope", link, err)
			}
			if link.Rel == "next" {
				next = parsed.Query().Get("offset")
				if next <= position {
					t.Fatal("non-advancing continuation", link)
				}
			}
		}
		if next == "" {
			break
		}
		position = next
	}
	if !reflect.DeepEqual(got, []string{"a", "c"}) || listCalls.Load() != 3 || getCalls.Load() != 0 || catalogCalls.Load() != 3 {
		t.Fatal("page request performed full/extra lookups or lost visibility", got, listCalls.Load(), getCalls.Load(), catalogCalls.Load())
	}
	// Routing membership is not the contents of the first (empty) discovery page.
	status, data, _ := read(t, e, api.Input{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections/c"})
	if status != 200 || !strings.Contains(string(data), `"title":"a-c"`) || getCalls.Load() != 1 || listCalls.Load() != 3 {
		t.Fatal("off-page authorized collection required listing all metadata", status, string(data))
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections/c/items"})
	if status != 200 {
		t.Fatal("off-page feature route disappeared", status)
	}
	for _, input := range []api.Input{{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections/b"}, {Method: "GET", Scope: "b", EscapedPath: "/ogc/collections/a"}, {Method: "GET", Scope: "b", EscapedPath: "/ogc/collections/a/items"}} {
		status, _, _ := read(t, e, input)
		if status != 404 || getCalls.Load() != 1 {
			t.Fatal("cross-scope route bypassed snapshot authorization", input, status, getCalls.Load())
		}
	}
	first := api.Input{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections", RawQuery: "offset=0&limit=1"}
	_, _, headers := read(t, e, first)
	first.IfNoneMatch = headers["ETag"]
	before := listCalls.Load()
	status, data, _ = read(t, e, first)
	if status != 304 || len(data) != 0 || listCalls.Load() != before+1 {
		t.Fatal("conditional page skipped provider visibility", status, len(data), listCalls.Load())
	}
	first.Scope = "b" // The empty wire document is otherwise exactly the same.
	status, _, headersB := read(t, e, first)
	if status != 200 || headersB["ETag"] == headers["ETag"] {
		t.Fatal("scope reused another tenant's page ETag", status, headersB)
	}
	first.Scope = "a"
	first.RawQuery = "offset=00&limit=1" // Same body, distinct accepted query.
	status, _, headersB = read(t, e, first)
	if status != 200 || headersB["ETag"] == headers["ETag"] {
		t.Fatal("query conditions reused a page ETag", status, headersB)
	}
	first.RawQuery = "offset=0&limit=1"
	before = listCalls.Load()
	revoked.Store(true)
	status, _, _ = read(t, e, first)
	if status != 403 || listCalls.Load() != before {
		t.Fatal("If-None-Match bypassed current authorization", status)
	}
}

func TestDirectoryProviderContractErrorsAndCancellation(t *testing.T) {
	zero, one, two, four := uint64(0), uint64(1), uint64(2), uint64(4)
	for name, page := range map[string]api.CollectionPage{
		"nonadvancing": {NextOffset: &zero},
		"backwards":    {PreviousOffset: &zero},
		"too-many":     {Collections: []common.Collection{{ID: "a"}, {ID: "b"}, {ID: "c"}}},
		"duplicate":    {Collections: []common.Collection{{ID: "a"}, {ID: "a"}}},
		"unpublished":  {Collections: []common.Collection{{ID: "private-b", Title: "DO-NOT-DISCLOSE"}}},
		"bad-total":    {Collections: []common.Collection{{ID: "a"}}, NumberMatched: &zero},
		"hidden-total": {NumberMatched: &four},
	} {
		t.Run(name, func(t *testing.T) {
			provider := directoryProvider{list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) { return page, nil }}
			e := engine(t, directoryCatalog(provider, "a", "b", "c"), 1)
			status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: "limit=2"})
			if status != 500 || strings.Contains(string(data), "DO-NOT-DISCLOSE") || strings.Contains(string(data), "private-b") {
				t.Fatal("invalid provider page escaped validation", status, string(data))
			}
		})
	}
	provider := directoryProvider{
		list: func(ctx context.Context, _ string, q api.CollectionQuery) (api.CollectionPage, error) {
			if err := ctx.Err(); err != nil {
				return api.CollectionPage{}, err
			}
			return api.CollectionPage{NextOffset: &two, PreviousOffset: &zero, NumberMatched: &one}, nil
		},
		get: func(context.Context, string, string) (common.Collection, error) {
			return common.Collection{ID: "b"}, nil
		},
	}
	e := engine(t, directoryCatalog(provider, "a"), 1)
	status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/a"})
	if status != 500 {
		t.Fatal("mismatched metadata lookup accepted", status)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	plan, err := e.Handle(ctx, api.Input{Method: "GET", EscapedPath: "/ogc/collections"})
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.Finish(t, plan)
	if plan.Status != 408 || !errors.Is(plan.ProtocolError, context.Canceled) {
		t.Fatal("cancellation lost", plan.Status, plan.ProtocolError)
	}
}

func TestInvalidProviderExtentIsInternalNotClientError(t *testing.T) {
	metadata := common.Collection{ID: "a", Title: "PRIVATE-METADATA", Extent: &common.Extent{Spatial: &common.SpatialExtent{BBox: [][]float64{{0, 100, 1, 101}}}}}
	provider := directoryProvider{
		list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
			return api.CollectionPage{Collections: []common.Collection{metadata}}, nil
		},
		get: func(context.Context, string, string) (common.Collection, error) { return metadata, nil },
	}
	e := engine(t, directoryCatalog(provider, "a"), 1)
	for _, path := range []string{"/ogc/collections", "/ogc/collections/a", "/ogc/%63ollections", "/ogc/%63ollections/a"} {
		plan, err := e.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: path})
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(plan.Body)
		finish := plan.Finish(int64(len(data)), err)
		var body common.Problem
		if err != nil || finish != nil || json.Unmarshal(data, &body) != nil || plan.Status != 500 || body.Code != "NoApplicableCode" || body.Detail != "Internal Server Error" || strings.Contains(string(data), "bbox") || strings.Contains(string(data), "PRIVATE-METADATA") {
			t.Fatal("invalid provider extent blamed client or leaked metadata", path, plan.Status, string(data), err, finish)
		}
		outer, ok := plan.ProtocolError.(*common.Error)
		var cause *common.Error
		if !ok || outer.Status != 500 || !errors.As(outer.Cause, &cause) || cause.Status != 400 {
			t.Fatal("internal metadata diagnostic cause lost", plan.ProtocolError)
		}
	}
	// Intentional provider failures retain their normal safe protocol mapping;
	// only validation of successfully returned metadata is an internal error.
	provider.get = func(context.Context, string, string) (common.Collection, error) {
		return common.Collection{}, common.ErrUnavailable
	}
	e = engine(t, directoryCatalog(provider, "a"), 1)
	status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/%63ollections/a"})
	if status != 503 {
		t.Fatal("provider failure category changed", status)
	}
}

func TestLazyCollectionMetadataHeadersLinksAndBudgets(t *testing.T) {
	provider := directoryProvider{
		list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
			return api.CollectionPage{Collections: []common.Collection{{ID: "a"}}}, nil
		},
		get: func(context.Context, string, string) (common.Collection, error) {
			return common.Collection{ID: "a", Title: "lazy", Links: []common.Link{
				{Href: "https://other.invalid/private", Rel: "items"},
				{Href: "https://other.invalid/map", Rel: "http://www.opengis.net/def/rel/ogc/1.0/map"},
				{Href: "https://example.test/license", Rel: "license"},
			}}, nil
		},
	}
	e := engine(t, directoryCatalog(provider, "a"), 1)
	input := api.Input{Method: "GET", Scope: "a", EscapedPath: "/ogc/collections/a", RawQuery: "f=json"}
	status, data, headers := read(t, e, input)
	if status != 200 || strings.Contains(string(data), "other.invalid") || !strings.Contains(string(data), "https://example.test/license") || !strings.Contains(string(data), "/ogc/collections/a/items") || headers["Cache-Control"] != "private, no-cache" {
		t.Fatal("lazy metadata changed authorized capabilities or cache", status, string(data), headers)
	}
	input.Method = "HEAD"
	// The host suppresses HEAD content and must Finish without reading it; the
	// protocol plan retains the GET representation's headers and length.
	head, err := e.Handle(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	finish := head.Finish(0, nil)
	if head.Status != 200 || head.Headers["ETag"] != headers["ETag"] || head.Headers["Content-Length"] != headers["Content-Length"] || finish != nil {
		t.Fatal("lazy metadata HEAD differs from GET", head.Status, head.Headers, finish)
	}
	input.Method = "GET"
	input.IfNoneMatch = headers["ETag"]
	status, data, _ = read(t, e, input)
	if status != 304 || len(data) != 0 {
		t.Fatal("lazy description conditional failed", status, string(data))
	}
	provider.get = func(context.Context, string, string) (common.Collection, error) {
		return common.Collection{ID: "a", Title: strings.Repeat("x", 4096)}, nil
	}
	limited, err := api.New(api.Config{Catalog: api.Static(mustDirectorySnapshot(t, directoryCatalog(provider, "a"))), Limits: api.Limits{MaxDocumentBytes: 1024}})
	if err != nil {
		t.Fatal(err)
	}
	status, data, _ = read(t, limited, api.Input{Method: "GET", EscapedPath: "/ogc/collections/a"})
	if status != 500 || strings.Contains(string(data), strings.Repeat("x", 50)) {
		t.Fatal("lazy metadata escaped document budget", status, string(data))
	}
}

func TestDirectoryLinkQueryBudgets(t *testing.T) {
	maximum := ^uint64(0)
	provider := directoryProvider{list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
		return api.CollectionPage{NextOffset: &maximum}, nil
	}}
	for _, tc := range []struct {
		budget int
		query  string
	}{{15, ""}, {20, "limit=1&offset=0"}} {
		snapshot := mustDirectorySnapshot(t, directoryCatalog(provider, "a"))
		e, err := api.New(api.Config{Catalog: api.Static(snapshot), Limits: api.Limits{MaxQueryBytes: tc.budget}})
		if err != nil {
			t.Fatal(err)
		}
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections", RawQuery: tc.query})
		if status != 500 || strings.Contains(string(data), `"rel":"next"`) {
			t.Fatal("unfollowable directory link returned", tc, status, string(data))
		}
	}
}

func TestDirectoryRequestRetainsPublishedViewAcrossReplacement(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	oldProvider := directoryProvider{list: func(ctx context.Context, _ string, _ api.CollectionQuery) (api.CollectionPage, error) {
		close(entered)
		select {
		case <-release:
			return api.CollectionPage{Collections: []common.Collection{{ID: "a", Title: "old-view"}}}, nil
		case <-ctx.Done():
			return api.CollectionPage{}, ctx.Err()
		}
	}}
	old, err := api.NewSnapshot(directoryCatalog(oldProvider, "a"))
	if err != nil {
		t.Fatal(err)
	}
	newProvider := directoryProvider{list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
		return api.CollectionPage{Collections: []common.Collection{{ID: "a", Title: "new-view"}}}, nil
	}}
	next, err := api.NewSnapshot(directoryCatalog(newProvider, "a"))
	if err != nil {
		t.Fatal(err)
	}
	var published api.AtomicCatalog
	if err := published.Publish(old); err != nil {
		t.Fatal(err)
	}
	e, err := api.New(api.Config{Catalog: published.Load})
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		plan *response.Plan
		err  error
	}
	result := make(chan outcome, 1)
	go func() {
		plan, err := e.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: "/ogc/collections"})
		result <- outcome{plan, err}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("provider did not start")
	}
	if err := published.Publish(next); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case first := <-result:
		if first.err != nil {
			t.Fatal(first.err)
		}
		data, err := io.ReadAll(first.plan.Body)
		finish := first.plan.Finish(int64(len(data)), err)
		if err != nil || finish != nil || !strings.Contains(string(data), "old-view") || strings.Contains(string(data), "new-view") {
			t.Fatal("one request mixed publication views", string(data), err, finish)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not finish")
	}
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections"})
	if status != 200 || !strings.Contains(string(data), "new-view") {
		t.Fatal("new request did not use new publication", status, string(data))
	}
}

func TestResolvedCollectionValidators(t *testing.T) {
	c := directoryCatalog(directoryProvider{list: func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
		return api.CollectionPage{Collections: []common.Collection{{ID: "z"}, {ID: "a"}}}, nil
	}})
	var revoked bool
	c.ResolveCollection = func(_ context.Context, _, id string) (api.Collection, error) {
		if revoked {
			return api.Collection{}, common.ErrNotFound
		}
		return api.Collection{Metadata: common.Collection{ID: id, Title: strings.Repeat("x", 300)}}, nil
	}
	snapshot := mustDirectorySnapshot(t, c)
	e, err := api.New(api.Config{Catalog: api.Static(snapshot)})
	if err != nil {
		t.Fatal(err)
	}
	in := api.Input{Method: "GET", EscapedPath: "/ogc/collections", Scope: "one"}
	status, data, headers := read(t, e, in)
	var page directoryDocument
	if status != 200 || json.Unmarshal(data, &page) != nil || len(page.Collections) != 2 || page.Collections[0].ID != "z" || page.Collections[1].ID != "a" || headers["ETag"] == "" {
		t.Fatal(status, string(data), headers)
	}
	small, err := api.New(api.Config{Catalog: api.Static(snapshot), Limits: api.Limits{MaxDocumentBytes: len(data) - 1}})
	if err != nil {
		t.Fatal(err)
	}
	if status, _, _ := read(t, small, in); status != 500 {
		t.Fatal("list ignored byte budget", status)
	}
	in.EscapedPath += "/z"
	status, data, headers = read(t, e, in)
	if status != 200 || headers["ETag"] == "" {
		t.Fatal(status, headers)
	}
	in.IfNoneMatch = headers["ETag"]
	if status, _, _ := read(t, e, in); status != 304 {
		t.Fatal(status)
	}
	in.Scope = "two"
	status, other, h := read(t, e, in)
	if status != 200 || string(other) != string(data) || h["ETag"] == "" || h["ETag"] == in.IfNoneMatch {
		t.Fatal(status, h)
	}
	revoked = true
	in.Scope = "one"
	if status, _, _ := read(t, e, in); status != 404 {
		t.Fatal(status)
	}
}

func TestResolvedGroupDiscovery(t *testing.T) {
	const base = "https://public.example/gis/groups/parent/child"
	var revoked bool
	var lists, lookups int
	provider := directoryProvider{list: func(_ context.Context, scope string, q api.CollectionQuery) (api.CollectionPage, error) {
		lists++
		if q.Limit != 4 || scope != "visible" {
			t.Fatalf("%s %+v", scope, q)
		}
		next := uint64(10)
		total := uint64(50)
		if q.Offset == 0 {
			return api.CollectionPage{NextOffset: &next, NumberMatched: &total}, nil
		}
		return api.CollectionPage{Collections: []common.Collection{{ID: "roads"}}, NumberMatched: &total}, nil
	}}
	c := directoryCatalog(provider)
	c.BaseURL = base
	c.Title = ""
	c.PreserveEmptyText = true
	c.CollectionPaging.ClampLimit = true
	c.ResolveCollection = func(_ context.Context, scope, id string) (api.Collection, error) {
		lookups++
		if revoked || id != "roads" {
			return api.Collection{}, common.ErrNotFound
		}
		result := api.Collection{Metadata: common.Collection{ID: id, Links: []common.Link{{Rel: "items", Href: "https://internal.example"}}}}
		if scope == "visible" {
			result.Features = &features.Service{Reader: &memoryFeatures{}}
		}
		return result, nil
	}
	snapshot, err := api.NewSnapshot(c)
	if err != nil {
		t.Fatal(err)
	}
	e, err := api.New(api.Config{Catalog: api.Static(snapshot), RequireAccept: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "/items", "/items/1", "/queryables"} {
		status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/gis/groups/parent/child/collections/roads" + suffix, RawQuery: "f=json", Accept: "text/plain"})
		if status != 406 || lookups != 0 {
			t.Fatalf("rejected format for %q returned %d with %d lookups", suffix, status, lookups)
		}
	}
	get := func(scope, path, query string, status int) string {
		t.Helper()
		got, body, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/gis/groups/parent/child" + path, Scope: scope, RawQuery: query})
		if got != status || strings.Contains(string(body), "internal.example") {
			t.Fatalf("%s: %d %s", path, got, body)
		}
		return string(body)
	}
	root := get("visible", "/", "", 200)
	if !strings.Contains(root, base+"/api") || !strings.Contains(root, `"title":""`) || !strings.Contains(root, `"description":""`) {
		t.Fatal(root)
	}
	for _, suffix := range []string{"/missing", "/items/a/extra", "/tiles/set/0", "/coverage/unknown", "/map/extra"} {
		get("visible", "/collections/roads"+suffix, "", 404)
	}
	if lookups != 0 {
		t.Fatalf("invalid routes caused %d lookups", lookups)
	}
	single := get("visible", "/collections/roads", "", 200)
	if lists != 0 || lookups != 1 || !strings.Contains(single, base+"/collections/roads/items") || !strings.Contains(single, `"title":""`) {
		t.Fatal(single)
	}
	if other := get("other", "/collections/roads", "", 200); strings.Contains(other, "/items") {
		t.Fatal(other)
	}
	get("other", "/collections/roads/items", "", 404)
	get("visible", "/collections/roads/items", "", 200)
	first := get("visible", "/collections", "limit="+strings.Repeat("9", 120), 200)
	var page directoryDocument
	if json.Unmarshal([]byte(first), &page) != nil || len(page.Collections) != 0 || len(page.Links) != 2 || page.Links[0].Href != base+"/collections?limit=4&offset=0" || page.Links[1].Href != base+"/collections?limit=4&offset=10" {
		t.Fatal(first)
	}
	second := get("visible", "/collections", "limit=4&offset=10", 200)
	if !strings.Contains(second, base+"/collections/roads/items") || !strings.Contains(second, `"description":""`) {
		t.Fatal(second)
	}
	conditional := api.Input{Method: "GET", Scope: "other", EscapedPath: "/gis/groups/parent/child/collections/roads"}
	_, _, headers := read(t, e, conditional)
	conditional.IfNoneMatch = headers["ETag"]
	if status, _, _ := read(t, e, conditional); status != 304 {
		t.Fatal("same scope", status)
	}
	conditional.Scope = "another"
	if status, _, _ := read(t, e, conditional); status != 200 {
		t.Fatal("different scope", status)
	}
	conditional.Scope = "other"
	revoked = true
	if status, _, _ := read(t, e, conditional); status != 404 {
		t.Fatal("after revocation", status)
	}
	get("visible", "/collections/roads", "", 404)
	get("visible", "/collections/roads/items", "", 404)
	get("visible", "/collections", "offset=10&limit=4", 404)
}

func TestIndependentDiscovery(t *testing.T) {
	c := directoryCatalog(nil, "roads")
	c.BaseURL = "https://public.example/root/group"
	docs, err := api.EncodeDiscovery(c)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Servers []struct{ URL string }
		Paths   map[string]json.RawMessage
	}
	if json.Unmarshal(docs.OpenAPI, &spec) != nil || len(spec.Servers) != 1 || spec.Servers[0].URL != c.BaseURL || spec.Paths["/collections/{collectionId}/items"] == nil || spec.Paths["/collections/{collectionId}/map"] != nil || !strings.Contains(string(docs.LandingPage), c.BaseURL+"/api") {
		t.Fatalf("%s %s", docs.OpenAPI, docs.LandingPage)
	}
	c.Collections[0].Features = nil
	c.BaseURL += "/nested"
	other, err := api.EncodeDiscovery(c)
	if err != nil || strings.Contains(string(other.OpenAPI), "/items") || !strings.Contains(string(other.OpenAPI), c.BaseURL) {
		t.Fatalf("%s %v", other.OpenAPI, err)
	}
}

type directoryDocument struct {
	Collections    []common.Collection
	Links          []common.Link
	NumberMatched  *uint64
	NumberReturned uint64
}

type directoryProvider struct {
	list func(context.Context, string, api.CollectionQuery) (api.CollectionPage, error)
	get  func(context.Context, string, string) (common.Collection, error)
}

func (p directoryProvider) Collections(ctx context.Context, scope string, q api.CollectionQuery) (api.CollectionPage, error) {
	return p.list(ctx, scope, q)
}

func (p directoryProvider) Collection(ctx context.Context, scope, id string) (common.Collection, error) {
	if p.get == nil {
		return common.Collection{}, common.ErrNotFound
	}
	return p.get(ctx, scope, id)
}

func directoryCatalog(provider api.CollectionMetadataProvider, ids ...string) api.Catalog {
	catalog := api.Catalog{Title: "Paged directory", BaseURL: "https://example.test/ogc", CollectionPaging: &api.CollectionPaging{DefaultLimit: 2, MaxLimit: 4, Provider: provider}}
	for _, id := range ids {
		catalog.Collections = append(catalog.Collections, api.Collection{Metadata: common.Collection{ID: id}, Features: &features.Service{Reader: &memoryFeatures{}}})
	}
	return catalog
}

func mustDirectorySnapshot(t *testing.T, catalog api.Catalog) *api.Snapshot {
	t.Helper()
	snapshot, err := api.NewSnapshot(catalog)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func directoryIDs(page directoryDocument) []string {
	ids := make([]string, 0, len(page.Collections))
	for _, c := range page.Collections {
		ids = append(ids, c.ID)
	}
	return ids
}

func assertDirectoryLinks(t *testing.T, page directoryDocument, next, previous string) {
	t.Helper()
	positions := map[string]string{}
	for _, link := range page.Links {
		u, err := url.Parse(link.Href)
		if err != nil || u.User != nil || u.Query().Get("limit") != "2" {
			t.Fatal("invalid directory link", link, err)
		}
		positions[link.Rel] = u.Query().Get("offset")
	}
	if positions["next"] != next || positions["prev"] != previous {
		t.Fatal("incorrect continuations", positions, next, previous)
	}
	if _, ok := positions["self"]; !ok {
		t.Fatal("missing self link")
	}
}
