package wfs

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

// ParsedRequest owns one immutable WFS request. Its selectors are untrusted
// until bound to the host's authorized catalog by Engine.HandleParsed.
// Accessors return independent copies. The zero value cannot be executed.
type ParsedRequest struct {
	wire   wireRequest
	params kvp.Params
}

// TypeName identifies a requested type before catalog binding. Namespace is
// empty when no explicit binding exists, including implicit GET prefixes.
type TypeName struct{ Prefix, Local, Namespace string }

// Parse reads GET KVP or POST XML without a catalog or Reader. Body remains
// owned by the caller. Parse checks syntax and limits. Catalog-dependent
// checks, including typed FES comparisons, take place in Engine.HandleParsed.
func Parse(ctx context.Context, input Input, limits owscore.Limits) (ParsedRequest, error) {
	staged, err := Stage(ctx, input, limits)
	if err != nil {
		return ParsedRequest{}, err
	}
	return staged.Validate(ctx)
}

func readInput(ctx context.Context, input Input, limits owscore.Limits, policy stagePolicy) (wireRequest, kvp.Params, error) {
	if err := ctx.Err(); err != nil {
		return wireRequest{}, kvp.Params{}, err
	}
	switch input.Method {
	case http.MethodGet:
		params, err := kvp.ParseWithMultilineValues(input.RawQuery, limits, policy.multiline...)
		if err != nil {
			return wireRequest{}, kvp.Params{}, err
		}
		wire, err := readKVP(params, policy.extensions)
		return wire, params, err
	case http.MethodPost:
		if err := limits.Validate(); err != nil {
			return wireRequest{}, kvp.Params{}, err
		}
		wire, err := readPOST(input, limits.Defaults(), policy.deferQueryCount)
		return wire, kvp.Params{}, err
	default:
		return wireRequest{}, kvp.Params{}, owscore.Fail(owscore.UnsupportedOperation, "METHOD", "Use GET or POST")
	}
}

// ParseDecoded reads one decoded occurrence per GET parameter in wire order.
// Bound the raw query before decoding. Limits apply to decoded bytes and
// separators. Items preserves list boundaries. Use Value for scalar fields.
func ParseDecoded(ctx context.Context, fields []kvp.DecodedParameter, limits owscore.Limits) (ParsedRequest, error) {
	staged, err := StageDecoded(ctx, fields, limits)
	if err != nil {
		return ParsedRequest{}, err
	}
	return staged.Validate(ctx)
}

func readDecoded(ctx context.Context, fields []kvp.DecodedParameter, limits owscore.Limits, multiline []string) (kvp.Params, error) {
	if err := ctx.Err(); err != nil {
		return kvp.Params{}, err
	}
	params, err := kvp.FromDecodedWithMultilineValues(fields, limits, multiline...)
	if err != nil {
		return kvp.Params{}, err
	}
	// A literal comma inside a name, version, coordinate or ID cannot become
	// another selector when represented in a WFS continuation URL.
	for _, field := range fields {
		if field.Items == nil {
			continue
		}
		key := kvp.Key(field.Name)
		switch key {
		case "NAMESPACES":
			for _, item := range field.Items {
				if ns, err := parseNamespaces(item); err != nil || len(ns) != 1 {
					return kvp.Params{}, owscore.Invalid(key)
				}
			}
		case "TYPENAMES", "TYPENAME", "RESOURCEID", "BBOX", "ACCEPTVERSIONS", "ACCEPTFORMATS", "SECTIONS":
			for _, item := range field.Items {
				if strings.TrimSpace(item) == "" || strings.ContainsRune(item, ',') {
					return kvp.Params{}, owscore.Invalid(key)
				}
			}
		default:
			return kvp.Params{}, owscore.Invalid(key)
		}
	}
	return params, nil
}

// Operation returns GetCapabilities, DescribeFeatureType or GetFeature.
func (p ParsedRequest) Operation() string { return p.wire.values["REQUEST"] }

// TypeNames returns the requested names in order. Duplicate aliases must
// resolve to the same collections during binding.
func (p ParsedRequest) TypeNames() []TypeName {
	names := p.wire.typeNames
	if len(names) == 0 {
		names = p.wire.aliases
	}
	out := make([]TypeName, len(names))
	for i, v := range names {
		prefix, name, ok := strings.Cut(strings.TrimSpace(v.text), ":")
		if !ok {
			name, prefix = prefix, ""
		}
		uri, bound := v.node.namespace(prefix)
		if !bound {
			uri = p.wire.namespaces[prefix]
		}
		out[i] = TypeName{Prefix: prefix, Local: name, Namespace: uri}
	}
	return out
}

// Namespaces returns KVP namespace bindings or bindings in scope at the
// XML query. TypeNames resolves declarations local to each XML type name.
func (p ParsedRequest) Namespaces() map[string]string {
	if p.wire.namespaces != nil {
		return maps.Clone(p.wire.namespaces)
	}
	out := make(map[string]string)
	if len(p.wire.typeNames) > 0 {
		for node := p.wire.typeNames[0].node; node != nil; node = node.parent {
			for k, v := range node.bindings {
				if _, ok := out[k]; !ok {
					out[k] = v
				}
			}
		}
	}
	return out
}

// ResourceIDs returns public RESOURCEID values or FES ResourceId references.
// XML mappings and collection membership are checked during binding.
func (p ParsedRequest) ResourceIDs() []string {
	root := p.wire.filter
	if root == nil {
		return slices.Clone(p.wire.ids)
	}
	var ids []string
	for _, child := range root.children {
		if child.name.Space == fesNS && child.name.Local == "ResourceId" {
			ids = append(ids, child.attribute("rid"))
		}
	}
	return ids
}

// FilterXML returns the FES selector, including inherited XML declarations.
// GET namespace declarations are also available through Namespaces.
func (p ParsedRequest) FilterXML() string { return p.wire.filterXML }

// BBox returns the requested CRS84 bounds, or nil when absent.
func (p ParsedRequest) BBox() []float64 { return slices.Clone(p.wire.bbox) }

func (w wireRequest) finish(ctx context.Context, limits owscore.Limits, params kvp.Params, crossingBBox bool) (ParsedRequest, error) {
	if err := ctx.Err(); err != nil {
		return ParsedRequest{}, err
	}
	if err := w.validate(limits.Defaults(), 0); err != nil {
		return ParsedRequest{}, err
	}
	if w.values["REQUEST"] == getFeature {
		if err := w.parseSelection(crossingBBox); err != nil {
			return ParsedRequest{}, err
		}
	}
	return ParsedRequest{wire: w, params: params}, nil
}

func (w *wireRequest) validate(limits owscore.Limits, maxCount uint64) error {
	params := w.values
	if params["REQUEST"] == getCapabilities {
		return checkCapabilities(params, true)
	}
	maximum := limits.MaxLayers
	if params["REQUEST"] == getFeature {
		maximum = 1
	}
	for _, names := range [][]qualifiedValue{w.typeNames, w.aliases} {
		if len(names) > maximum {
			return owscore.Invalid("TYPENAMES")
		}
		for _, v := range names {
			prefix, name, qualified := strings.Cut(strings.TrimSpace(v.text), ":")
			if !qualified {
				name = prefix
			}
			if !ncName.MatchString(name) || qualified && !namePattern.MatchString(prefix) {
				return owscore.Invalid("TYPENAMES")
			}
			if qualified && v.node != nil {
				if uri, ok := v.node.namespace(prefix); !ok || uri == "" {
					return owscore.Invalid("TYPENAMES")
				}
			}
		}
	}
	format := params["OUTPUTFORMAT"]
	if params["REQUEST"] == describeFeatureType {
		if format != "" && !xmlFormat(format) && featureFormat(format) != GML32 {
			return owscore.Invalid("OUTPUTFORMAT")
		}
		return nil
	}
	var err error
	if raw := params["COUNT"]; raw != "" {
		w.count, err = kvp.ParseUint(raw)
		if err != nil || maxCount != 0 && w.count > maxCount {
			return owscore.Invalid("COUNT")
		}
	}
	if raw := params["STARTINDEX"]; raw != "" {
		w.start, err = kvp.ParseUint(raw)
		if err != nil {
			return owscore.Invalid("STARTINDEX")
		}
	}
	switch params["RESULTTYPE"] {
	case "", "results", "hits":
	default:
		return owscore.Invalid("RESULTTYPE")
	}
	w.media = featureFormat(format)
	if w.media == "" {
		return owscore.Invalid("OUTPUTFORMAT")
	}
	selectors := 0
	for _, present := range []bool{params["RESOURCEID"] != "", w.filter != nil, params["BBOX"] != "", w.extension.Name != ""} {
		if present {
			selectors++
		}
	}
	if selectors > 1 || w.extensionConflict {
		return owscore.Fail(owscore.InvalidParameter, "FILTER", "Use a single selection parameter")
	}
	if raw := params["RESOURCEID"]; raw != "" {
		w.ids = resourceIDList(raw)
		for _, id := range w.ids {
			if id == "" {
				return owscore.Invalid("RESOURCEID")
			}
		}
	} else if len(w.typeNames) == 0 && len(w.aliases) == 0 {
		return owscore.Missing("TYPENAMES")
	}
	return nil
}

func (w *wireRequest) parseSelection(crossingBBox bool) error {
	if raw := w.values["BBOX"]; raw != "" {
		var err error
		w.bbox, err = parseBBox(raw, crossingBBox)
		if err != nil {
			return err
		}
	}
	f := w.filter
	if f == nil {
		return nil
	}
	if f.name.Space != fesNS || f.name.Local != "Filter" || len(f.children) == 0 || !f.allows(true) {
		return owscore.Invalid("FILTER")
	}
	if f.children[0].name.Local == "ResourceId" {
		for _, node := range f.children {
			if node.name.Space != fesNS || node.name.Local != "ResourceId" || len(node.children) != 0 || !node.allows(false, "rid") || strings.TrimSpace(node.attribute("rid")) == "" {
				return owscore.Invalid("FILTER")
			}
		}
	} else if len(f.children) != 1 {
		return owscore.Invalid("FILTER")
	}
	return nil
}
