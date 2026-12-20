package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
)

// GeoJSONOptions configures the GeoJSON feature collection. Its zero value
// uses generated WFS IDs, encoded properties, and pagination links.
type GeoJSONOptions struct {
	// PreserveFeatures emits each validated Feature.GeoJSON as a raw JSON value.
	PreserveFeatures bool
	// OmitLinks leaves the collection's links member out, including on paged results.
	OmitLinks bool
	// MaxFeatureBytes bounds a preserved feature, including whitespace and
	// escaping. Zero uses Config.MaxResponseBytes.
	MaxFeatureBytes int
}

type geoJSONCollection[T any] struct {
	Type           string        `json:"type"`
	Features       []T           `json:"features"`
	NumberMatched  uint64        `json:"numberMatched"`
	NumberReturned int           `json:"numberReturned"`
	TimeStamp      time.Time     `json:"timeStamp"`
	Links          []common.Link `json:"links,omitempty"`
}

type preparedFeature struct {
	id         string
	raw        json.RawMessage
	shape      geometry
	properties []property
}

type property struct {
	name  string
	text  string
	value any
}

func (e *Engine) encodeFeatures(ctx context.Context, req request, page Page, stamp time.Time) ([]byte, error) {
	ft := req.types[0]
	preserve := req.media == common.GeoJSON && e.geoJSON.PreserveFeatures
	features, err := prepareFeatures(ctx, req.query, ft, page.Features, e.maxResponseBytes, preserve)
	if err != nil {
		return nil, err
	}
	if req.media == common.GeoJSON {
		var links []common.Link
		if !e.geoJSON.OmitLinks {
			links = e.pageLinks(req, page)
		}
		if preserve {
			raw, err := e.preserveGeoJSON(ctx, page.Features, ft.dimensions)
			if err != nil {
				return nil, err
			}
			return jsonutil.Marshal(geoJSONCollection[json.RawMessage]{
				"FeatureCollection", raw, page.NumberMatched, len(raw), stamp, links,
			}, e.maxResponseBytes)
		}
		return encodeGeoJSON(features, page.NumberMatched, links, stamp, e.maxResponseBytes)
	}
	links := e.pageLinks(req, page)
	w := xmlutil.New(e.maxResponseBytes)
	schemaURL := e.endpoint + "?" + url.Values{
		"SERVICE": {"WFS"}, "VERSION": {Version}, "REQUEST": {describeFeatureType}, "TYPENAMES": {e.prefix + ":" + ft.name},
	}.Encode()
	attrs := []xmlutil.Attr{
		xmlutil.A("xmlns:wfs", wfsNS), xmlutil.A("xmlns:gml", gmlNS), xmlutil.A("xmlns:xsi", xsiNS), xmlutil.A("xmlns:"+e.prefix, e.namespace),
		xmlutil.A("xsi:schemaLocation", wfsNS+" "+wfsSchema+" "+e.namespace+" "+schemaURL),
		xmlutil.A("timeStamp", stamp.Format(time.RFC3339Nano)), xmlutil.A("numberMatched", strconv.FormatUint(page.NumberMatched, 10)),
		xmlutil.A("numberReturned", strconv.Itoa(len(features))),
	}
	for _, link := range links {
		attrs = append(attrs, xmlutil.A(link.Rel, link.Href))
	}
	w.Start("wfs:FeatureCollection", attrs...)
	for _, feature := range features {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		feature.write(w, e.prefix, ft)
	}
	w.End()
	return w.Bytes()
}

func prepareFeatures(ctx context.Context, query Query, ft *featureType, features []Feature, maximum int, preserve bool) ([]preparedFeature, error) {
	var out []preparedFeature
	if !preserve {
		out = make([]preparedFeature, 0, len(features))
	}
	requested := make(map[string]bool, len(query.ResourceIDs))
	for _, id := range query.ResourceIDs {
		requested[id] = true
	}
	seen := make(map[string]bool, len(features))
	budget := jsonutil.Budget(maximum)
	for _, item := range features {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validID(item.ID) || seen[item.ID] || len(requested) > 0 && !requested[item.ID] {
			return nil, fmt.Errorf("WFS provider returned an invalid, repeated, or unrequested feature ID")
		}
		seen[item.ID] = true
		id := item.ID
		if !preserve {
			id = featureID(ft, id)
		}
		if err := budget.Take(len(id)); err != nil {
			return nil, err
		}
		if err := budget.Raw(item.Geometry); err != nil {
			return nil, err
		}
		shape, err := decodeGeometry(item.Geometry, ft.dimensions, 0)
		if err != nil {
			return nil, err
		}
		feature := preparedFeature{id: id, raw: item.Geometry, shape: shape}
		validated := 0
		for _, field := range ft.fields {
			raw, present := item.Properties[field.Name]
			if !present {
				continue
			}
			if err := budget.Raw(raw); err != nil {
				return nil, err
			}
			p, err := prepareProperty(field, raw)
			if err != nil {
				return nil, err
			}
			validated++
			if !preserve {
				feature.properties = append(feature.properties, p)
			}
		}
		if validated != len(item.Properties) {
			return nil, fmt.Errorf("WFS provider returned an undeclared field")
		}
		if !preserve {
			out = append(out, feature)
		}
	}
	return out, nil
}

func (f preparedFeature) write(w *xmlutil.Writer, prefix string, ft *featureType) {
	w.Start("wfs:member")
	w.Start(prefix+":"+ft.name, xmlutil.A("gml:id", f.id))
	if f.shape.name == "" {
		w.Element(prefix+":geometry", "", xmlutil.A("xsi:nil", "true"))
	} else {
		w.Start(prefix + ":geometry")
		var serial uint64
		f.shape.write(w, ft, f.id, &serial)
		w.End()
	}
	for _, item := range f.properties {
		name := prefix + ":" + XMLName(item.name)
		if item.value == nil {
			w.Element(name, "", xmlutil.A("xsi:nil", "true"))
		} else {
			w.Element(name, item.text)
		}
	}
	w.End()
	w.End()
}

func encodeGeoJSON(features []preparedFeature, matched uint64, links []common.Link, stamp time.Time, maximum int) ([]byte, error) {
	type geoFeature struct {
		Type       string          `json:"type"`
		ID         string          `json:"id"`
		Geometry   json.RawMessage `json:"geometry"`
		Properties map[string]any  `json:"properties"`
	}
	collection := geoJSONCollection[geoFeature]{
		"FeatureCollection", make([]geoFeature, 0, len(features)), matched, len(features), stamp, links,
	}
	for _, f := range features {
		props := make(map[string]any, len(f.properties))
		for _, item := range f.properties {
			props[item.name] = item.value
		}
		collection.Features = append(collection.Features, geoFeature{Type: "Feature", ID: f.id, Geometry: f.raw, Properties: props})
	}
	return jsonutil.Marshal(collection, maximum)
}

func (e *Engine) preserveGeoJSON(ctx context.Context, items []Feature, dimensions int) ([]json.RawMessage, error) {
	maxFeatureBytes := e.geoJSON.MaxFeatureBytes
	if maxFeatureBytes == 0 {
		maxFeatureBytes = e.maxResponseBytes
	}
	out := make([]json.RawMessage, 0, len(items))
	budget := jsonutil.Budget(e.maxResponseBytes)
	for _, item := range items {
		if len(item.GeoJSON) > maxFeatureBytes {
			return nil, jsonutil.ErrTooLarge
		}
		before := budget
		if err := budget.Raw(item.GeoJSON); err != nil {
			return nil, err
		}
		if int(before-budget) > maxFeatureBytes {
			return nil, jsonutil.ErrTooLarge
		}
		if err := validateGeoJSONFeature(ctx, item, dimensions); err != nil {
			return nil, err
		}
		out = append(out, item.GeoJSON)
	}
	return out, nil
}

func validateGeoJSONFeature(ctx context.Context, item Feature, dimensions int) error {
	if len(item.GeoJSON) == 0 {
		return fmt.Errorf("WFS provider is missing the original GeoJSON feature")
	}
	var object map[string]json.RawMessage
	if err := jsonutil.Decode(ctx, bytes.NewReader(item.GeoJSON), int64(len(item.GeoJSON)), &object); err != nil {
		return fmt.Errorf("invalid original GeoJSON feature: %w", err)
	}
	var kind string
	if json.Unmarshal(object["type"], &kind) != nil || kind != "Feature" ||
		object["crs"] != nil || object["features"] != nil || object["coordinates"] != nil || object["geometries"] != nil {
		return fmt.Errorf("invalid original GeoJSON feature")
	}
	rawID := object["id"]
	if len(rawID) == 0 || !matchesGeoJSONID(rawID, item.ID) {
		return fmt.Errorf("original GeoJSON ID differs from the WFS provider ID")
	}
	if raw := object["geometry"]; raw == nil || !equalJSONValue(raw, item.Geometry) {
		return fmt.Errorf("original GeoJSON geometry differs from the WFS provider geometry")
	}
	var properties map[string]json.RawMessage
	if json.Unmarshal(object["properties"], &properties) != nil || len(properties) != len(item.Properties) {
		return fmt.Errorf("original GeoJSON properties differ from the WFS provider properties")
	}
	for name, value := range item.Properties {
		if raw := properties[name]; raw == nil || !equalJSONValue(raw, value) {
			return fmt.Errorf("original GeoJSON properties differ from the WFS provider properties")
		}
	}
	if raw := object["bbox"]; raw != nil {
		var ordinates []ordinate
		if json.Unmarshal(raw, &ordinates) != nil || len(ordinates) != 2*dimensions {
			return fmt.Errorf("invalid original GeoJSON bbox")
		}
		var bbox [6]float64
		for i, value := range ordinates {
			bbox[i] = float64(value)
		}
		if common.ValidateBBox(bbox[:len(ordinates)], true) != nil {
			return fmt.Errorf("invalid original GeoJSON bbox")
		}
	}
	return nil
}

func matchesGeoJSONID(raw json.RawMessage, id string) bool {
	switch raw[0] {
	case '"':
		var text string
		return json.Unmarshal(raw, &text) == nil && text == id
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return string(raw) == id
	default:
		return false
	}
}

func equalJSONValue(raw, expected json.RawMessage) bool {
	if expected == nil {
		expected = json.RawMessage("null")
	}
	if bytes.Equal(raw, bytes.TrimSpace(expected)) {
		return true
	}
	rawDecoder := json.NewDecoder(bytes.NewReader(raw))
	rawDecoder.UseNumber()
	expectedDecoder := json.NewDecoder(bytes.NewReader(expected))
	expectedDecoder.UseNumber()
	var actual, value any
	return rawDecoder.Decode(&actual) == nil && expectedDecoder.Decode(&value) == nil && reflect.DeepEqual(actual, value)
}

func prepareProperty(field Field, raw json.RawMessage) (property, error) {
	p := property{name: field.Name}
	if raw == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return p, nil
	}
	raw = bytes.TrimSpace(raw)
	if !json.Valid(raw) {
		return p, fmt.Errorf("WFS provider property %q is invalid JSON", field.Name)
	}
	text := string(raw)
	switch field.Type {
	case cql2.String, cql2.Date, cql2.Timestamp:
		if raw[0] == '"' && json.Unmarshal(raw, &text) == nil {
			if literal, ok := scalarLiteral(field.Type, text); ok {
				p.text, p.value = literal.Text, literal.Text
				return p, nil
			}
		}
	case cql2.Integer, cql2.Number:
		if raw[0] == '-' || (raw[0] >= '0' && raw[0] <= '9') {
			if _, ok := scalarLiteral(field.Type, text); ok {
				p.text, p.value = text, json.Number(text)
				return p, nil
			}
		}
	case cql2.Boolean:
		if text == "true" || text == "false" {
			p.text, p.value = text, text == "true"
			return p, nil
		}
	}
	return p, fmt.Errorf("WFS provider property %q does not match its declared type", field.Name)
}

func (e *Engine) pageLinks(req request, page Page) []common.Link {
	if req.query.Count == 0 || page.NumberMatched == 0 {
		return nil
	}
	appendLink := func(links []common.Link, rel string, offset uint64) []common.Link {
		req.pageParams.Set("STARTINDEX", strconv.FormatUint(offset, 10))
		query := req.pageParams.Encode()
		if len(query) > e.limits.MaxQueryBytes || len(req.pageParams) > e.limits.MaxParameters {
			return links
		}
		return append(links, common.Link{Rel: rel, Href: e.endpoint + "?" + query, Type: req.media})
	}
	var links []common.Link
	offset := min(req.query.StartIndex, page.NumberMatched)
	if offset != 0 {
		links = appendLink(links, "previous", offset-min(offset, req.query.Count))
	}
	next := offset + uint64(len(page.Features))
	if next < page.NumberMatched {
		links = appendLink(links, "next", next)
	}
	return links
}
