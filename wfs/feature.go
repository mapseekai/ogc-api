package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
)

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
	features, err := prepareFeatures(ctx, req.query, ft, page.Features, e.maxResponseBytes)
	if err != nil {
		return nil, err
	}
	links := e.pageLinks(req, page)
	if req.media == common.GeoJSON {
		return encodeGeoJSON(features, page.NumberMatched, links, stamp, e.maxResponseBytes)
	}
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

func prepareFeatures(ctx context.Context, query Query, ft *featureType, features []Feature, maximum int) ([]preparedFeature, error) {
	out := make([]preparedFeature, 0, len(features))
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
		id := featureID(ft, item.ID)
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
			feature.properties = append(feature.properties, p)
		}
		if len(feature.properties) != len(item.Properties) {
			return nil, fmt.Errorf("WFS provider returned an undeclared field")
		}
		out = append(out, feature)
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
	collection := struct {
		Type           string        `json:"type"`
		Features       []geoFeature  `json:"features"`
		NumberMatched  uint64        `json:"numberMatched"`
		NumberReturned int           `json:"numberReturned"`
		TimeStamp      time.Time     `json:"timeStamp"`
		Links          []common.Link `json:"links,omitempty"`
	}{"FeatureCollection", make([]geoFeature, 0, len(features)), matched, len(features), stamp, links}
	for _, f := range features {
		props := make(map[string]any, len(f.properties))
		for _, item := range f.properties {
			props[item.name] = item.value
		}
		collection.Features = append(collection.Features, geoFeature{Type: "Feature", ID: f.id, Geometry: f.raw, Properties: props})
	}
	return jsonutil.Marshal(collection, maximum)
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
