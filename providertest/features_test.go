package providertest_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/providertest"
)

func TestCheckFeatures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values common.Query
		ids    []string
	}{
		{"cursor", common.Query{"kind": "road", "limit": "1"}, []string{"main", "park"}},
		{"offset", common.Query{"offset": "0", "limit": "2"}, []string{"main", "rail", "park"}},
		{"empty", common.Query{"kind": "water"}, nil},
		{"explicit CRS", common.Query{"crs": common.CRS84}, []string{"main", "rail", "park"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fixture{}
			service := features.Service{Reader: r, Options: features.Options{OffsetPagination: true, FilterProperties: []string{"kind"}}}
			if tc.values["crs"] != "" {
				r.crs, _ = common.CRSByURI(common.CRS84)
				service.Options.CRS = &features.CRSOptions{Supported: []common.CRS{r.crs}}
			}
			query, err := features.ParseQuery(tc.values, service.Options)
			if err != nil {
				t.Fatal(err)
			}
			request := features.Request{CollectionID: "routes", Query: query}
			if err := providertest.CheckFeatures(t.Context(), service, request, tc.ids...); err != nil {
				t.Fatal(err)
			}
			if r.opens != r.closes || r.lookups != len(tc.ids) || !r.closedEarly || r.eofs == 0 {
				t.Fatalf("reader lifecycle: %+v", r)
			}
			if query.Cursor != "" || query.Offset != nil && *query.Offset != 0 {
				t.Fatal("modified first-page request")
			}
		})
	}
}

func TestCheckFeaturesRejectsBrokenReaders(t *testing.T) {
	for _, failure := range []string{
		"ignored filter", "extra item", "wrong item", "ignored cancellation",
		"missing cursor", "wrong count", "close failure", "open failure",
		"read failure", "joined EOF", "missing iterator", "unexpected offset", "extra page",
		"missing CRS", "missing item CRS", "stalled offset",
	} {
		t.Run(failure, func(t *testing.T) {
			r := &fixture{failure: failure}
			service := features.Service{Reader: r, Options: features.Options{FilterProperties: []string{"kind"}}}
			if failure == "missing CRS" || failure == "missing item CRS" {
				crs, _ := common.CRSByURI(common.CRS84)
				service.Options.CRS = &features.CRSOptions{Supported: []common.CRS{crs}}
			}
			values := common.Query{"kind": "road", "limit": "1"}
			if failure == "stalled offset" {
				values["offset"] = "0"
				service.Options.OffsetPagination = true
			}
			query, err := features.ParseQuery(values, service.Options)
			if err != nil {
				t.Fatal(err)
			}

			request := features.Request{CollectionID: "routes", Query: query}
			err = providertest.CheckFeatures(t.Context(), service, request, "main", "park")
			if err == nil {
				t.Fatal("accepted broken provider")
			}
			if r.opens != r.closes {
				t.Fatalf("opens=%d closes=%d", r.opens, r.closes)
			}
			if (failure == "open failure" || failure == "read failure" || failure == "joined EOF" || failure == "close failure") && !errors.Is(err, errBackend) {
				t.Fatalf("lost provider error: %v", err)
			}
		})
	}
}

func TestCheckFeaturesRejectsCanceledRequest(t *testing.T) {
	r := &fixture{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	request := features.Request{CollectionID: "routes", Query: features.Query{Limit: 1}}
	if err := providertest.CheckFeatures(ctx, features.Service{Reader: r}, request); !errors.Is(err, context.Canceled) || r.opens != 0 {
		t.Fatalf("canceled request: err=%v opens=%d", err, r.opens)
	}
}

func ExampleCheckFeatures() {
	// Substitute the Reader for a stable test dataset in your application.
	service := features.Service{
		Reader:  &fixture{},
		Options: features.Options{FilterProperties: []string{"kind"}},
	}
	query, err := features.ParseQuery(common.Query{"kind": "road", "limit": "1"}, service.Options)
	if err != nil {
		panic(err)
	}
	request := features.Request{CollectionID: "routes", Query: query}
	fmt.Println(providertest.CheckFeatures(context.Background(), service, request, "main", "park"))
	// Output: <nil>
}

var errBackend = errors.New("backend failure")

type fixture struct {
	crs                          common.CRS
	opens, closes, lookups, eofs int
	closedEarly                  bool
	failure                      string
}

func (r *fixture) Items(_ context.Context, request features.Request) (features.Page, error) {
	q := request.Query
	ids := []string{"main", "rail", "park"}
	if r.failure != "ignored filter" {
		switch q.Properties["kind"] {
		case "road":
			ids = []string{"main", "park"}
		case "water":
			ids = nil
		}
	}
	start := uint64(0)
	if q.Offset != nil {
		start = *q.Offset
	} else if q.Cursor != "" {
		n, err := strconv.ParseUint(q.Cursor, 10, 64)
		if err != nil {
			return features.Page{}, err
		}
		start = n
	}
	count := uint64(len(ids))
	end := min(start+q.Limit, count)
	page := features.Page{NumberMatched: &count, CRS: r.crs}
	if end < count {
		if q.Offset != nil {
			page.NextOffset = &end
		} else {
			page.NextCursor = strconv.FormatUint(end, 10)
		}
	}
	switch r.failure {
	case "missing item CRS":
		page.CRS = q.OutputCRS
	case "ignored filter":
		page.NumberMatched = nil
	case "extra item":
		end = count
	case "missing cursor":
		page.NextCursor = ""
	case "stalled offset":
		page.NextOffset = &start
	case "wrong count":
		count++
	case "missing iterator":
		return features.Page{}, nil
	case "unexpected offset":
		page.NextOffset = &end
	case "extra page":
		if end == count {
			page.NextCursor = "3"
		}
	}
	page.Items = &cursor{reader: r, ids: ids[start:end]}
	r.opens++
	if r.failure == "open failure" && r.opens == 3 {
		return page, errBackend
	}
	return page, nil
}

func (r *fixture) Item(_ context.Context, request features.Request) (features.Feature, error) {
	r.lookups++
	if request.CollectionID != "routes" || request.Query.Limit != 0 || request.Query.Properties != nil {
		return features.Feature{}, common.ErrNotFound
	}
	if r.failure == "wrong item" {
		return features.Feature{ID: "wrong"}, nil
	}
	if request.Query.OutputCRS.URI != common.CRS84 {
		return features.Feature{}, common.Invalid("crs")
	}
	return features.Feature{ID: request.ItemID, CRS: r.crs}, nil
}

type cursor struct {
	reader *fixture
	ids    []string
	read   bool
}

func (c *cursor) Next(ctx context.Context) (features.Feature, error) {
	c.read = true
	if err := ctx.Err(); err != nil && c.reader.failure != "ignored cancellation" {
		return features.Feature{}, err
	}
	if c.reader.failure == "read failure" {
		return features.Feature{}, errBackend
	}
	if len(c.ids) == 0 {
		c.reader.eofs++
		if c.reader.failure == "joined EOF" {
			return features.Feature{}, errors.Join(io.EOF, errBackend)
		}
		return features.Feature{}, io.EOF
	}
	id := c.ids[0]
	c.ids = c.ids[1:]
	return features.Feature{ID: id}, nil
}

func (c *cursor) Close() error {
	c.reader.closes++
	if !c.read {
		c.reader.closedEarly = true
	}
	if c.reader.failure == "close failure" && c.reader.opens == 3 {
		return errBackend
	}
	return nil
}
