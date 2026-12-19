package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func ExampleNew() {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Roads",
		BaseURL: "https://example.org/ogc",
		Collections: []api.Collection{{
			Metadata: common.Collection{ID: "roads", Title: "Roads"},
			Features: &features.Service{Reader: roads{}},
		}},
	})
	if err != nil {
		panic(err)
	}
	engine, err := api.New(api.Config{Catalog: api.Static(snapshot)})
	if err != nil {
		panic(err)
	}
	plan, err := engine.Handle(context.Background(), api.Input{
		Method: "GET", EscapedPath: "/ogc/collections/roads/items",
	})
	if err != nil {
		panic(err)
	}
	data, readErr := io.ReadAll(plan.Body) // This fixture contains a single feature.
	if err := plan.Finish(int64(len(data)), readErr); err != nil {
		panic(err)
	}
	var page struct{ Features []features.Feature }
	if err := json.Unmarshal(data, &page); err != nil {
		panic(err)
	}
	fmt.Println(plan.Status, page.Features[0].ID)
	// Output: 200 main
}

// This one-row fixture has no geometry or temporal extent.
type roads struct{}

func (roads) Items(ctx context.Context, request features.Request) (features.Page, error) {
	if err := ctx.Err(); err != nil {
		return features.Page{}, err
	}
	if request.Query.Cursor != "" {
		return features.Page{}, common.Invalid("cursor")
	}
	return features.Page{Items: &roadIterator{}}, nil
}

func (roads) Item(ctx context.Context, request features.Request) (features.Feature, error) {
	if request.ItemID != "main" {
		return features.Feature{}, common.ErrNotFound
	}
	return features.Feature{ID: "main"}, ctx.Err()
}

type roadIterator struct{ done bool }

func (it *roadIterator) Next(ctx context.Context) (features.Feature, error) {
	if err := ctx.Err(); err != nil {
		return features.Feature{}, err
	}
	if it.done {
		return features.Feature{}, io.EOF
	}
	it.done = true
	return features.Feature{ID: "main"}, nil
}

func (it *roadIterator) Close() error { return nil }
