package api_test

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
)

const dynamicCollectionPath = "/collections/{collectionId}"

func TestDeclaredOpenAPIDynamicCollections(t *testing.T) {
	decl := dynamicAPIDeclaration()
	data, err := api.EncodeOpenAPI(decl)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenAPI    string
		Servers    []struct{ URL string }
		Security   []map[string][]string
		Components struct {
			Schemas         map[string]json.RawMessage
			SecuritySchemes map[string]api.OpenAPISecurityScheme
		}
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name     string
				In       string
				Required bool
				Schema   api.OpenAPISchema
			}
			Security    []map[string][]string
			Responses   map[string]json.RawMessage
			Deprecated  bool
			RequestBody *struct{ Required bool }
		}
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.0.3" || len(doc.Servers) != 1 || doc.Servers[0].URL != "https://example.test/groups/east/ogc" {
		t.Fatal("unexpected servers", doc.OpenAPI, doc.Servers)
	}
	if len(doc.Paths) != 4 || doc.Paths[dynamicCollectionPath+"/items/{featureId}"] != nil || doc.Paths["/tileMatrixSets"] != nil {
		t.Fatal("advertised an undeclared operation", doc.Paths)
	}
	for path, methods := range doc.Paths {
		for method, operation := range methods {
			if len(operation.Responses["304"]) != 0 || strings.Contains(string(operation.Responses["200"]), "ETag") {
				t.Fatal("advertised conditional responses", path, method)
			}
			for _, parameter := range operation.Parameters {
				if parameter.Name == "If-None-Match" || parameter.Name == "cursor" {
					t.Fatal("advertised an undeclared request parameter", path, method, parameter)
				}
				if parameter.Name == "collectionId" && (parameter.In != "path" || !parameter.Required ||
					parameter.Schema["format"] != "uuid" || parameter.Schema["enum"] != nil) {
					t.Fatal("made-up collection identifiers", parameter)
				}
			}
		}
	}
	items := doc.Paths[dynamicCollectionPath+"/items"]["get"]
	parameters := make(map[string]api.OpenAPISchema)
	for _, parameter := range items.Parameters {
		parameters[parameter.Name] = parameter.Schema
	}
	if parameters["limit"]["maximum"] != float64(10000) || parameters["offset"]["maximum"] != float64(2147483647) ||
		parameters["filter"]["maxLength"] != float64(2048) || !reflect.DeepEqual(parameters["filter-lang"]["enum"], []any{"cql2-text"}) {
		t.Fatal("missing host limits", parameters)
	}
	deprecated := doc.Paths[dynamicCollectionPath+"/items"]["post"]
	if !deprecated.Deprecated || deprecated.RequestBody == nil || !deprecated.RequestBody.Required || deprecated.Responses["405"] == nil {
		t.Fatal("missing deprecated host operation", deprecated)
	}
	for _, alt := range doc.Security {
		for name, scopes := range alt {
			if _, ok := doc.Components.SecuritySchemes[name]; !ok || scopes == nil || len(scopes) != 0 {
				t.Fatal("invalid security reference", alt)
			}
		}
	}
	if len(doc.Security) != 2 || doc.Components.SecuritySchemes["basicAuth"].Scheme != "basic" ||
		doc.Components.SecuritySchemes["apiKey"].Name != "X-API-Key" ||
		doc.Paths["/"]["get"].Security == nil || len(doc.Paths["/"]["get"].Security) != 0 {
		t.Fatal("security policy differs", doc.Security, doc.Components.SecuritySchemes, doc.Paths["/"])
	}
	if doc.Components.Schemas["HostFeature"] == nil || doc.Components.Schemas["FeatureCollection"] == nil ||
		!strings.Contains(string(items.Responses["200"]), "#/components/schemas/HostFeature") {
		t.Fatal("missing schema references", doc.Components.Schemas, items.Responses)
	}
	e := engine(t, api.Catalog{Title: "Empty", BaseURL: decl.BaseURL}, 1)
	status, body, _ := read(t, e, api.Input{Method: "GET",
		EscapedPath: "/groups/east/ogc/collections/00000000-0000-4000-8000-000000000001/items"})
	if status != 404 {
		t.Fatal("publication registered a runtime operation", status, string(body))
	}
}

func TestDeclaredOpenAPIConditionalReadsAreOptIn(t *testing.T) {
	decl := dynamicAPIDeclaration()
	decl.Operations[0].ConditionalRead = true
	b, err := api.EncodeOpenAPI(decl)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct{ Name string }
			Responses  map[string]struct {
				Content map[string]json.RawMessage
				Headers map[string]json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	root := doc.Paths["/"]["get"]
	if len(root.Parameters) != 1 || root.Parameters[0].Name != "If-None-Match" ||
		root.Responses["200"].Headers["ETag"] == nil || root.Responses["304"].Headers["ETag"] == nil || root.Responses["304"].Content != nil {
		t.Fatal("wrong conditional read contract", root)
	}
	if _, exists := doc.Paths["/collections"]["get"].Responses["304"]; exists {
		t.Fatal("enabled conditionals on another operation")
	}
}

func TestDeclaredOpenAPIExactDocumentLimit(t *testing.T) {
	d := api.OpenAPIDeclaration{BaseURL: "https://example.test", Title: "Roads"}
	for i := range 35 {
		d.Operations = append(d.Operations, api.OpenAPIOperation{
			Path: "/roads/" + strconv.Itoa(i), Method: "GET", Responses: map[string]api.OpenAPIResponse{"200": {Description: "Road"}},
		})
	}
	document, err := api.EncodeOpenAPI(d)
	if err != nil {
		t.Fatal(err)
	}
	d.MaxDocumentBytes = len(document)
	if data, err := api.EncodeOpenAPI(d); err != nil || string(data) != string(document) {
		t.Fatalf("exact limit: %d bytes, %v", len(data), err)
	}
	d.MaxDocumentBytes--
	if data, err := api.EncodeOpenAPI(d); err == nil || data != nil {
		t.Fatal("oversized document returned")
	}
}

func TestDeclaredOpenAPIRejectsConflictsAndUnresolvableReferences(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*api.OpenAPIDeclaration)
	}{
		{"oversized document", func(d *api.OpenAPIDeclaration) { d.MaxDocumentBytes = 1000 }},
		{"nonpublic base", func(d *api.OpenAPIDeclaration) { d.BaseURL += "?token=private" }},
		{"duplicate route", func(d *api.OpenAPIDeclaration) { d.Operations = append(d.Operations, d.Operations[0]) }},
		{"duplicate operation ID", func(d *api.OpenAPIDeclaration) { d.Operations[1].ID = d.Operations[0].ID }},
		{"template collision", func(d *api.OpenAPIDeclaration) {
			d.Operations = append(d.Operations, api.OpenAPIOperation{Path: "/collections/{id}", Method: "HEAD",
				Parameters: []api.OpenAPIParameter{{Name: "id", In: "path"}}, Responses: d.Operations[0].Responses})
		}},
		{"missing path parameter", func(d *api.OpenAPIDeclaration) { d.Operations[2].Parameters = nil }},
		{"unknown path parameter", func(d *api.OpenAPIDeclaration) {
			d.Operations[2].Parameters = []api.OpenAPIParameter{{Name: "typo", In: "path"}}
		}},
		{"duplicate query parameter", func(d *api.OpenAPIDeclaration) {
			d.Operations[3].Parameters = append(d.Operations[3].Parameters, d.Operations[3].Parameters[1])
		}},
		{"unknown security scheme", func(d *api.OpenAPIDeclaration) {
			d.Operations[0].Security = []api.OpenAPISecurityRequirement{{"unknown"}}
		}},
		{"incomplete security scheme", func(d *api.OpenAPIDeclaration) {
			d.SecuritySchemes["apiKey"] = api.OpenAPISecurityScheme{Type: "apiKey", In: "header"}
		}},
		{"built-in schema redefinition", func(d *api.OpenAPIDeclaration) { d.Schemas["Collection"] = api.OpenAPISchema{"type": "string"} }},
		{"unresolved schema", func(d *api.OpenAPIDeclaration) {
			d.Schemas["HostFeature"] = api.OpenAPISchema{"allOf": []api.OpenAPISchema{{"$ref": "#/components/schemas/doesNotExist"}}}
		}},
		{"unresolved pointer", func(d *api.OpenAPIDeclaration) {
			d.Schemas["HostFeature"] = api.OpenAPISchema{"$ref": "#/components/schemas/Feature/properties/missing"}
		}},
		{"external schema", func(d *api.OpenAPIDeclaration) {
			d.Schemas["HostFeature"] = api.OpenAPISchema{"$ref": "https://example.test/schema"}
		}},
		{"no response", func(d *api.OpenAPIDeclaration) { d.Operations[0].Responses = nil }},
		{"conditional write", func(d *api.OpenAPIDeclaration) { d.Operations[4].ConditionalRead = true }},
		{"conflicting conditions", func(d *api.OpenAPIDeclaration) {
			d.Operations[0].ConditionalRead = true
			d.Operations[0].Responses["304"] = api.OpenAPIResponse{Description: "already declared"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := dynamicAPIDeclaration()
			tc.change(&d)
			if data, err := api.EncodeOpenAPI(d); err == nil || data != nil {
				t.Fatalf("accepted invalid declaration: %d bytes, %v", len(data), err)
			}
		})
	}
}

func dynamicAPIDeclaration() api.OpenAPIDeclaration {
	collectionID := api.OpenAPIParameter{Name: "collectionId", In: "path", Schema: api.OpenAPISchema{"type": "string", "format": "uuid"}}
	return api.OpenAPIDeclaration{
		BaseURL: "https://example.test/groups/east/ogc/", Title: "Authorized datasets",
		Schemas: map[string]api.OpenAPISchema{
			"HostFeature": {"allOf": []api.OpenAPISchema{{"$ref": "#/components/schemas/FeatureCollection"}}},
		},
		SecuritySchemes: map[string]api.OpenAPISecurityScheme{
			"apiKey":    {Type: "apiKey", In: "header", Name: "X-API-Key"},
			"basicAuth": {Type: "http", Scheme: "basic"},
		},
		Security: []api.OpenAPISecurityRequirement{{"apiKey"}, {"basicAuth"}},
		Operations: []api.OpenAPIOperation{
			{Path: "/", Method: "GET", ID: "landing", Responses: declaredJSONResponse(common.JSON, "LandingPage"),
				Security: []api.OpenAPISecurityRequirement{}},
			{Path: "/collections", Method: "GET", ID: "collections", Responses: declaredJSONResponse(common.JSON, "Collections")},
			{Path: dynamicCollectionPath, Method: "GET", ID: "collection", Parameters: []api.OpenAPIParameter{collectionID},
				Responses: declaredJSONResponse(common.JSON, "Collection")},
			{Path: dynamicCollectionPath + "/items", Method: "GET", ID: "items", Parameters: []api.OpenAPIParameter{
				collectionID,
				{Name: "limit", In: "query", Schema: api.OpenAPISchema{"type": "integer", "minimum": 1, "maximum": 10000, "default": 10}},
				{Name: "offset", In: "query", Schema: api.OpenAPISchema{"type": "integer", "minimum": 0, "maximum": 2147483647}},
				{Name: "filter", In: "query", Schema: api.OpenAPISchema{"type": "string", "maxLength": 2048}},
				{Name: "filter-lang", In: "query", Schema: api.OpenAPISchema{"type": "string", "enum": []string{"cql2-text"}}},
			}, Responses: declaredJSONResponse(common.GeoJSON, "HostFeature")},
			{Path: dynamicCollectionPath + "/items", Method: "POST", ID: "legacyCreate", Deprecated: true,
				Parameters: []api.OpenAPIParameter{collectionID}, RequestBody: &api.OpenAPIRequestBody{
					Required: true, Content: map[string]api.OpenAPISchema{common.GeoJSON: {"$ref": "#/components/schemas/Feature"}},
				}, Responses: map[string]api.OpenAPIResponse{"405": {Description: "Collection is read-only"}}},
		},
	}
}

func declaredJSONResponse(media, schema string) map[string]api.OpenAPIResponse {
	return map[string]api.OpenAPIResponse{"200": {Description: "Successful response", Content: map[string]api.OpenAPISchema{
		media: {"$ref": "#/components/schemas/" + schema},
	}}}
}
