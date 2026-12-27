package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/kvp"
)

// GeoJSONOptions configures the GeoJSON feature collection. Its zero value
// uses generated WFS IDs, encoded properties, and pagination links.
type GeoJSONOptions struct {
	// PreserveFeatures emits each validated Feature.GeoJSON as a raw JSON value.
	PreserveFeatures bool
	// RawFeatures validates Feature.GeoJSON without a second property and
	// geometry model. Mutually exclusive with PreserveFeatures. New copies it.
	RawFeatures *RawFeaturePolicy
	// OmitLinks leaves the collection's links member out, including on paged results.
	OmitLinks bool
	// MaxFeatureBytes bounds a preserved or raw feature, including whitespace and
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
	features, err := e.prepareFeatures(ctx, req, page.Features)
	if err != nil {
		return nil, err
	}
	var links []common.Link
	if req.media != common.GeoJSON || !e.geoJSON.OmitLinks {
		links, err = e.pageLinks(ctx, req, page)
		if err != nil {
			return nil, err
		}
	}
	if req.media == common.GeoJSON {
		if raw := features.raw; raw != nil {
			return jsonutil.Marshal(geoJSONCollection[json.RawMessage]{
				"FeatureCollection", raw, page.NumberMatched, len(raw), stamp, links,
			}, e.maxResponseBytes)
		}
		return encodeGeoJSON(features.typed, page.NumberMatched, links, stamp, e.maxResponseBytes)
	}
	w := xmlutil.New(e.maxResponseBytes)
	schemaURL := e.endpoint + "?" + url.Values{
		"SERVICE": {"WFS"}, "VERSION": {Version}, "REQUEST": {describeFeatureType}, "TYPENAMES": {e.prefix + ":" + ft.name},
	}.Encode()
	attrs := []xmlutil.Attr{
		xmlutil.A("xmlns:wfs", wfsNS), xmlutil.A("xmlns:gml", gmlNS), xmlutil.A("xmlns:xsi", xsiNS), xmlutil.A("xmlns:"+e.prefix, e.namespace),
		xmlutil.A("xsi:schemaLocation", wfsNS+" "+wfsSchema+" "+e.namespace+" "+schemaURL),
		xmlutil.A("timeStamp", stamp.Format(time.RFC3339Nano)), xmlutil.A("numberMatched", strconv.FormatUint(page.NumberMatched, 10)),
		xmlutil.A("numberReturned", strconv.Itoa(len(features.typed))),
	}
	for _, link := range links {
		attrs = append(attrs, xmlutil.A(link.Rel, link.Href))
	}
	w.Start("wfs:FeatureCollection", attrs...)
	for _, feature := range features.typed {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		feature.write(w, e.prefix, ft)
	}
	w.End()
	return w.Bytes()
}

type featureBatch struct {
	typed []preparedFeature
	raw   []json.RawMessage
}

func (e *Engine) prepareFeatures(ctx context.Context, req request, features []Feature) (featureBatch, error) {
	if len(features) > e.maxResponseBytes {
		return featureBatch{}, jsonutil.ErrTooLarge
	}
	ft, query := req.types[0], req.query
	raw := req.media == common.GeoJSON && e.geoJSON.RawFeatures != nil
	preserve := raw || req.media == common.GeoJSON && e.geoJSON.PreserveFeatures
	var out featureBatch
	if preserve {
		out.raw = make([]json.RawMessage, 0, len(features))
	} else {
		out.typed = make([]preparedFeature, 0, len(features))
	}
	var public map[string]bool
	if req.media == common.GeoJSON && e.geoJSONID != nil {
		public = make(map[string]bool, len(features))
	}
	rawBudget := jsonutil.Budget(e.maxResponseBytes)
	requested := make(map[string]bool, len(query.ResourceIDs))
	for _, id := range query.ResourceIDs {
		requested[id] = true
	}
	seen := make(map[string]bool, len(features))
	budget := jsonutil.Budget(e.maxResponseBytes)
	for _, item := range features {
		if err := ctx.Err(); err != nil {
			return featureBatch{}, err
		}
		if !validID(item.ID) || seen[item.ID] || len(requested) > 0 && !requested[item.ID] {
			return featureBatch{}, fmt.Errorf("WFS provider returned an invalid, repeated, or unrequested feature ID")
		}
		seen[item.ID] = true
		id := item.ID
		if public != nil {
			mapped, err := e.mapGeoJSONID(ctx, ft, item.ID)
			if err != nil {
				return featureBatch{}, err
			}
			if public[mapped] {
				return featureBatch{}, fmt.Errorf("repeated public GeoJSON ID")
			}
			public[mapped] = true
			id = mapped
		} else if req.media == GML32 && ft.featurePrefix != "" {
			id = ft.featurePrefix + "." + id
			if !ncName.MatchString(id) {
				return featureBatch{}, fmt.Errorf("invalid published GML feature ID")
			}
		} else if !preserve {
			id = featureID(ft, id)
		}
		if err := budget.Take(len(id)); err != nil {
			return featureBatch{}, err
		}
		if !raw {
			feature, err := prepareTypedFeature(ft, item, id, &budget, preserve)
			if err != nil {
				return featureBatch{}, err
			}
			if !preserve {
				out.typed = append(out.typed, feature)
				continue
			}
		}
		if err := e.geoJSON.validateFeature(ctx, item, id, ft, &rawBudget); err != nil {
			return featureBatch{}, err
		}
		out.raw = append(out.raw, item.GeoJSON)
	}
	return out, nil
}

func prepareTypedFeature(ft *featureType, item Feature, id string, budget *jsonutil.Budget, preserve bool) (preparedFeature, error) {
	if err := budget.Raw(item.Geometry); err != nil {
		return preparedFeature{}, err
	}
	shape, err := decodeGeometry(item.Geometry, ft.dimensions, 0, false)
	if err != nil {
		return preparedFeature{}, err
	}
	feature := preparedFeature{id: id, raw: item.Geometry, shape: shape}
	validated := 0
	for _, field := range ft.fields {
		raw, present := item.Properties[field.Name]
		if !present {
			continue
		}
		if err := budget.Raw(raw); err != nil {
			return preparedFeature{}, err
		}
		p, err := prepareProperty(field, raw)
		if err != nil {
			return preparedFeature{}, err
		}
		validated++
		if !preserve {
			feature.properties = append(feature.properties, p)
		}
	}
	if validated != len(item.Properties) {
		return preparedFeature{}, fmt.Errorf("WFS provider returned an undeclared field")
	}
	return feature, nil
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
		name := prefix + ":" + ft.publicFields[item.name]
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

func (o GeoJSONOptions) validateFeature(ctx context.Context, item Feature, id string, ft *featureType, budget *jsonutil.Budget) error {
	if len(item.GeoJSON) > o.MaxFeatureBytes {
		return jsonutil.ErrTooLarge
	}
	before := *budget
	if err := budget.Raw(item.GeoJSON); err != nil {
		return err
	}
	if int(before-*budget) > o.MaxFeatureBytes {
		return jsonutil.ErrTooLarge
	}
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
	if len(rawID) == 0 || !matchesGeoJSONID(rawID, id) {
		return fmt.Errorf("original GeoJSON ID differs from the expected public ID")
	}
	dimensions := ft.dimensions
	if o.RawFeatures != nil {
		if item.Geometry != nil || item.Properties != nil {
			return fmt.Errorf("unexpected duplicate GeoJSON input")
		}
		var err error
		dimensions, err = o.RawFeatures.validate(ctx, object, ft)
		if err != nil {
			return err
		}
	} else {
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
	}
	return validateGeoJSONBBox(object["bbox"], dimensions)
}

func validateGeoJSONBBox(raw json.RawMessage, dimensions int) error {
	if raw == nil {
		return nil
	}
	var ordinates []ordinate
	if json.Unmarshal(raw, &ordinates) != nil || len(ordinates) != 2*dimensions {
		return fmt.Errorf("invalid GeoJSON bbox")
	}
	var bbox [6]float64
	for i, value := range ordinates {
		bbox[i] = float64(value)
	}
	if common.ValidateBBox(bbox[:len(ordinates)], true) != nil {
		return fmt.Errorf("invalid GeoJSON bbox")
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
			if field.ExactNumberOutput {
				if _, err := cql2.ParseNumberLiteral(text); err != nil {
					return p, fmt.Errorf("invalid exact number for property %q: %w", field.Name, err)
				}
			} else if _, ok := scalarLiteral(field.Type, text); !ok {
				break
			}
			p.text, p.value = text, json.Number(text)
			return p, nil
		}
	case cql2.Boolean:
		if text == "true" || text == "false" {
			p.text, p.value = text, text == "true"
			return p, nil
		}
	}
	return p, fmt.Errorf("WFS provider property %q does not match its declared type", field.Name)
}

func (e *Engine) pageLinks(ctx context.Context, req request, page Page) ([]common.Link, error) {
	if req.query.Count == 0 {
		return nil, nil
	}
	offset := min(req.query.StartIndex, page.NumberMatched)
	next := offset + uint64(len(page.Features))
	previous := offset
	if e.previousFromStartIndex {
		previous = req.query.StartIndex
	}
	hasPrevious := previous != 0
	previous -= min(previous, req.query.Count)
	hasNext := next < page.NumberMatched
	if e.maxPageOffset != 0 {
		hasPrevious = hasPrevious && previous <= e.maxPageOffset
		hasNext = hasNext && next <= e.maxPageOffset
	}
	if !hasPrevious && !hasNext {
		return nil, nil
	}
	if e.pageFilter != nil && req.query.Filter != nil {
		ext, err := e.pageFilter(ctx, req.query)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ext != (FilterExtension{}) {
			field := kvp.DecodedParameter{Name: ext.Name, Value: ext.Value}
			_, err := kvp.FromDecodedWithMultilineValues([]kvp.DecodedParameter{field}, e.limits, e.stagePolicy.multiline...)
			if err != nil || !e.stagePolicy.allows(ext) {
				return nil, fmt.Errorf("invalid WFS page filter extension")
			}
			req.pageParams.Del("FILTER")
			req.pageParams.Set(ext.Name, ext.Value)
		}
	}
	startKey := "STARTINDEX"
	if e.lowerPageKeys {
		params := make(url.Values, len(req.pageParams))
		for k, v := range req.pageParams {
			params[strings.ToLower(k)] = v
		}
		req.pageParams = params
		startKey = "startindex"
	}
	appendLink := func(links []common.Link, rel string, offset uint64) []common.Link {
		req.pageParams.Set(startKey, strconv.FormatUint(offset, 10))
		query := req.pageParams.Encode()
		endpoint := e.pageEndpoint
		if _, fixed, hasQuery := strings.Cut(endpoint, "?"); hasQuery {
			if len(query)+len(fixed)+1 > e.limits.MaxQueryBytes {
				return links
			}
			endpoint += "&"
		} else {
			endpoint += "?"
		}
		if len(query) > e.limits.MaxQueryBytes || len(req.pageParams)+e.pageParameters > e.limits.MaxParameters {
			return links
		}
		return append(links, common.Link{Rel: rel, Href: endpoint + query, Type: req.media})
	}
	var links []common.Link
	if hasPrevious {
		links = appendLink(links, "previous", previous)
	}
	if hasNext {
		links = appendLink(links, "next", next)
	}
	return links, nil
}
