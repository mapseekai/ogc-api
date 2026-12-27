package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/tiles"
)

func TestResolvedTilesReusePublishedGrid(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	resource := c.Collections[0]
	c.Collections = nil
	c.CollectionPaging = &api.CollectionPaging{Provider: directoryProvider{}}
	c.ResolveCollection = func(context.Context, string, string) (api.Collection, error) { return resource, nil }
	e := engine(t, c, 1)
	c.MatrixSets[0].CRS = "changed"
	c.MatrixSets[0].Matrices[0].MatrixWidth = 1
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local"})
	var doc tiles.TileSet
	if status != 200 || json.Unmarshal(data, &doc) != nil || doc.CRS != common.CRS84 {
		t.Fatal(status, string(data))
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/1"})
	if status != 200 || string(data) != "tile" {
		t.Fatal(status, string(data))
	}
}

func TestPublishedTileLimits(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	grid := &c.MatrixSets[0]
	matrix := grid.Matrices[0]
	matrix.ID = "L01"
	matrix.MatrixWidth = 4
	matrix.MatrixHeight = 3
	grid.Matrices = append(grid.Matrices, matrix)
	limits := []tiles.Limit{{MatrixID: "L01", MinRow: 1, MaxRow: 2, MinCol: 1, MaxCol: 2}, {MatrixID: "L00", MaxCol: 1}}
	c.Collections[0].Tiles[0].Limits = limits
	want := slices.Clone(limits)
	e := engine(t, c, 1)
	limits[0] = tiles.Limit{MatrixID: "L00"}
	if _, err := api.NewSnapshot(c); err == nil {
		t.Fatal("duplicate matrix accepted")
	}
	const path = "/ogc/collections/roads/tiles"
	for _, suffix := range []string{"", "/local"} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path + suffix})
		var doc tiles.TileSet
		if suffix == "" {
			var list struct {
				TileSets []tiles.TileSet `json:"tilesets"`
			}
			if json.Unmarshal(data, &list) != nil || len(list.TileSets) != 1 {
				t.Fatal(string(data))
			}
			doc = list.TileSets[0]
		} else if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if status != 200 || doc.CRS != common.CRS84 || !slices.Equal(doc.Limits, want) {
			t.Fatal(status, doc.Limits)
		}
	}
	for _, tc := range []struct {
		tile string
		want int
	}{
		{"L01/1/1", 200}, {"L01/2/2", 200}, {"L01/0/1", 404}, {"L01/1/0", 404}, {"L01/1/3", 404}, {"L00/0/1", 200},
	} {
		if status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path + "/local/" + tc.tile}); status != tc.want {
			t.Errorf("%s returned %d", tc.tile, status)
		}
	}
}

func TestTileRequiredEmptyMediaParameter(t *testing.T) {
	const selected = `image/png;profile=""`
	for _, tc := range []struct {
		media  string
		status int
	}{{"image/png", 500}, {selected, 200}, {selected + ";extra=yes", 200}} {
		t.Run(tc.media, func(t *testing.T) {
			closed := 0
			c := catalog(&memoryFeatures{}, tiles.ReaderFunc(func(context.Context, tiles.Request) (response.Payload, error) {
				return response.Stream(tc.media, &closeCountingBody{Reader: strings.NewReader("x"), closed: &closed}, 1), nil
			}))
			c.Collections[0].Tiles[0].Formats = []string{selected}
			status, body, _ := read(t, engine(t, c, 1), api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0", Accept: selected})
			if status != tc.status || closed != 1 {
				t.Fatal(status, string(body), closed)
			}
		})
	}
}

func TestTileConditionalResults(t *testing.T) {
	for _, tc := range []struct {
		name, condition string
		state           response.State
		allowEmpty      bool
		backendError    error
		status          int
	}{
		{name: "content", status: 200},
		{name: "mismatch", condition: `"other"`, status: 200},
		{name: "match", condition: `"v1"`, status: 304},
		{name: "weak", condition: `W/"v1"`, status: 304},
		{name: "wildcard", condition: "*", status: 304},
		{name: "backend_not_modified", condition: `"v1"`, state: response.NotModified, status: 304},
		{name: "unsolicited_not_modified", state: response.NotModified, status: 500},
		{name: "allowed_empty", state: response.NoContent, allowEmpty: true, status: 204},
		{name: "disallowed_empty", state: response.NoContent, status: 500},
		{name: "backend_failure", state: response.NoContent, allowEmpty: true, backendError: errors.New("backend failed"), status: 500},
		{name: "authorization_failure", condition: "*", backendError: common.ErrForbidden, status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var received tiles.Request
			closed := 0
			reader := tiles.ReaderFunc(func(_ context.Context, request tiles.Request) (response.Payload, error) {
				received = request
				p := response.Payload{State: tc.state}
				if tc.state == response.Content {
					p = response.Stream("application/vnd.mapbox-vector-tile", &closeCountingBody{Reader: strings.NewReader("encoded-tile"), closed: &closed}, 12)
				}
				p.ContentEncoding = "gzip"
				p.Cache = response.Cache{ETag: `"v1"`, CacheControl: "private, max-age=60", LastModified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
				p.Vary = "Authorization, X-API-Key"
				return p, tc.backendError
			})
			c := catalog(&memoryFeatures{}, reader)
			c.Collections[0].Tiles[0].AllowNoContent = tc.allowEmpty
			e := engine(t, c, 1)
			status, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0", IfNoneMatch: tc.condition, AcceptEncoding: "gzip"})
			if status != tc.status || received.Conditions.IfNoneMatch != tc.condition || received.Conditions.AcceptEncoding != "gzip" {
				t.Fatal(status, string(data), received)
			}
			if tc.state == response.Content && closed != 1 {
				t.Fatal("body not closed exactly once", closed)
			}
			if status == 200 && (string(data) != "encoded-tile" || headers["Content-Encoding"] != "gzip") {
				t.Fatal("encoding or bytes changed", string(data), headers)
			}
			if status == 204 || status == 304 {
				if len(data) != 0 || headers["Content-Length"] != "" || headers["Content-Type"] != "" {
					t.Fatal("bodyless response leaked entity", string(data), headers)
				}
			}
			if status < 400 {
				for _, vary := range []string{"Authorization", "X-API-Key", "Accept", "Accept-Encoding"} {
					if !slices.ContainsFunc(strings.Split(headers["Vary"], ","), func(token string) bool {
						return strings.EqualFold(strings.TrimSpace(token), vary)
					}) {
						t.Fatal("lost Vary", headers)
					}
				}
				if headers["ETag"] != `"v1"` || headers["Cache-Control"] != "private, max-age=60" || headers["Last-Modified"] == "" {
					t.Fatal("lost cache metadata", headers)
				}
			}
			status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/"})
			if status != 200 {
				t.Fatal("result leaked admission", status)
			}
		})
	}
}

func TestTileInvalidCoordinateDoesNotBecomeEmpty(t *testing.T) {
	calls := 0
	c := catalog(&memoryFeatures{}, tiles.ReaderFunc(func(context.Context, tiles.Request) (response.Payload, error) {
		calls++
		return response.Payload{State: response.NoContent}, nil
	}))
	c.Collections[0].Tiles[0].AllowNoContent = true
	e := engine(t, c, 1)
	status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/2/0", IfNoneMatch: "*"})
	if status != 404 || calls != 0 {
		t.Fatal(status, calls)
	}
}

func BenchmarkTileParallel(b *testing.B) {
	e := engine(b, catalog(&memoryFeatures{}, tileReader("tile")), 1024)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			plan, err := e.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/tiles/local/L00/0/0"})
			if err != nil {
				b.Error(err)
				return
			}
			n, err := io.Copy(io.Discard, plan.Body)
			if finish := plan.Finish(n, err); finish != nil {
				b.Error(finish)
				return
			}
			if plan.Status != 200 || plan.ProtocolError != nil {
				b.Errorf("status %d, protocol error %v", plan.Status, plan.ProtocolError)
				return
			}
		}
	})
}

func tileReader(value string) tiles.Reader {
	return tiles.ReaderFunc(func(context.Context, tiles.Request) (response.Payload, error) {
		return response.Bytes("application/vnd.mapbox-vector-tile", []byte(value)), nil
	})
}
