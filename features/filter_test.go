package features_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/features"
)

func TestQueryableFieldNameEncoding(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{"invalid UTF-8", "\xff", false}, {"NUL", "id\x00", false}, {"unicode", "道路", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := features.FilterOptions{QuotedPropertyNames: true, Queryables: map[string]features.Queryable{tc.field: {Type: cql2.String}}}
			err := o.Validate()
			if (err == nil) != tc.valid || tc.name == "invalid UTF-8" && !errors.Is(err, cql2.ErrInvalidOptions) {
				t.Fatal(err)
			}
		})
	}
}

func TestFilterDeclarationValidationAndResolution(t *testing.T) {
	policy := features.FilterOptions{Queryables: map[string]features.Queryable{"name": {Type: cql2.String}, "unused": {Type: cql2.Number, Format: "uri"}}}
	options := features.Options{Filter: &policy}
	values := common.Query{"filter": "name = 'oak'"}
	if _, err := features.ParseQuery(values, options); err == nil {
		t.Fatal("accepted invalid unused declaration")
	}
	if _, err := policy.Schema("", "", ""); err == nil {
		t.Fatal("published invalid declaration")
	}
	delete(policy.Queryables, "unused")
	for _, tc := range []struct {
		lang   cql2.Language
		filter string
	}{
		{cql2.Text, "name = 'oak'"}, {cql2.JSON, `{"op":"=","args":[{"property":"name"},"oak"]}`},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			v := common.Query{"filter": tc.filter, "filter-lang": string(tc.lang), "filter-crs": common.CRS84}
			q, err := features.ParseQuery(v, options)
			if err != nil || q.Filter == nil || q.Filter.Language != tc.lang || q.Filter.CRS != common.CRS84 {
				t.Fatal(q, err)
			}
			delete(policy.Queryables, "name")
			policy.Queryables["other"] = features.Queryable{Type: cql2.String}
			_, err = features.ParseQuery(v, options)
			if !errors.Is(err, cql2.ErrUnknownProperty) {
				t.Fatal(err)
			}
			delete(policy.Queryables, "other")
			policy.Queryables["name"] = features.Queryable{Type: cql2.String}
		})
	}
}

func TestQueryableSchemaTypesAndOwnership(t *testing.T) {
	policy := features.FilterOptions{Queryables: map[string]features.Queryable{
		"name": {Type: cql2.String, Title: "Road name"}, "height": {Type: cql2.Number}, "count": {Type: cql2.Integer}, "active": {Type: cql2.Boolean},
		"day": {Type: cql2.Date}, "observed": {Type: cql2.Timestamp}, "geom": {Type: cql2.GeometryType, Format: "geometry-linestring", Role: "primary-geometry"},
	}, Operators: []cql2.Operator{cql2.SIntersects}}
	prepared := policy.Defaults()
	policy.Queryables["name"] = features.Queryable{Type: cql2.Number}
	policy.Operators[0] = cql2.Like
	schema, err := prepared.Schema("https://example.test/collections/roads/queryables", "Roads", "Road network")
	if err != nil {
		t.Fatal(err)
	}
	if schema.Schema != "https://json-schema.org/draft/2020-12/schema" || schema.ID != "https://example.test/collections/roads/queryables" || schema.Type != "object" || schema.AdditionalProperties {
		t.Fatal(schema)
	}
	if schema.Properties["name"].Type != "string" || schema.Properties["name"].Title != "Road name" || schema.Properties["day"].Format != "date" || schema.Properties["observed"].Format != "date-time" || schema.Properties["geom"].Type != "" || schema.Properties["geom"].Format != "geometry-linestring" {
		t.Fatal(schema.Properties)
	}
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	geometry := wire["properties"].(map[string]any)["geom"].(map[string]any)
	if _, ok := geometry["type"]; ok {
		t.Fatal("spatial schema must omit type")
	}
	if _, ok := geometry["$ref"]; ok {
		t.Fatal("spatial schema must omit ref")
	}
	schema.Properties["name"] = features.QueryableSchema{Type: "integer"}
	schema.Languages[0] = cql2.JSON
	schema.Operators[len(schema.Operators)-1] = cql2.Like
	schema.FilterCRS[0] = "changed"
	again, err := prepared.Schema(schema.ID, "", "")
	if err != nil || again.Properties["name"].Type != "string" || again.Languages[0] != cql2.Text || again.FilterCRS[0] != common.CRS84 || !reflect.DeepEqual(again.Operators, (cql2.Options{Operators: prepared.Operators}).SupportedOperators()) {
		t.Fatal("schema mutation changed policy", err)
	}
	if !reflect.DeepEqual(prepared.Operators, []cql2.Operator{cql2.SIntersects}) {
		t.Fatal("caller mutation changed prepared policy")
	}
}

func TestFilterPolicyRejectsUnsupportedDeclarations(t *testing.T) {
	for _, policy := range []features.FilterOptions{
		{},
		{Queryables: map[string]features.Queryable{"name": {Type: "object"}}},
		// The Features queryables schema currently supports temporal instants,
		// not interval-valued properties; never mislabel one as a timestamp.
		{Queryables: map[string]features.Queryable{"period": {Type: cql2.IntervalType}}},
		{Queryables: map[string]features.Queryable{"geom": {Type: cql2.GeometryType, Format: "geometry-invalid"}}},
		{Queryables: map[string]features.Queryable{"day": {Type: cql2.Date, Format: "date-time"}}},
		{Queryables: map[string]features.Queryable{"name": {Type: cql2.String, Format: "date"}}},
		{Queryables: map[string]features.Queryable{"n": {Type: cql2.Number, Format: "uuid"}}},
		{Operators: []cql2.Operator{"sql"}}, {Operators: []cql2.Operator{cql2.Like, cql2.Like}},
		{Languages: []cql2.Language{"cql"}}, {Languages: []cql2.Language{cql2.Text, cql2.Text}}, {Languages: []cql2.Language{cql2.JSON}},
		{Limits: cql2.Limits{MaxNodes: 5000}},
	} {
		if err := policy.Validate(); err == nil {
			t.Fatal("invalid policy accepted", policy)
		}
	}
}

func BenchmarkFilterDeclarations(b *testing.B) {
	for _, n := range []int{1, 4096} {
		policy := features.FilterOptions{Queryables: make(map[string]features.Queryable, n)}
		for i := 0; i < n; i++ {
			policy.Queryables[fmt.Sprintf("q%d", i)] = features.Queryable{Type: cql2.Number}
		}
		options := features.Options{Filter: &policy}
		values := common.Query{"filter": "q0 = 1"}
		b.Run(fmt.Sprintf("parse/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := features.ParseQuery(values, options); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("schema/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if s, err := policy.Schema("", "", ""); err != nil || len(s.Properties) != n {
					b.Fatal(err)
				}
			}
		})
	}
}
