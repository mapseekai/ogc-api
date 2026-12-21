package wfs

import (
	"context"
	"mime"
	"net/url"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

type request struct {
	operation  string
	types      []*featureType
	query      Query
	media      string
	pageParams url.Values
}

type wireRequest struct {
	extension         FilterExtension
	extensionConflict bool
	multipleQueries   bool
	values            map[string]string
	typeNames         []qualifiedValue
	namespaces        map[string]string
	filter            *xmlNode
	filterXML         string
	bodyBytes         int
	aliases           []qualifiedValue
	ids               []string
	bbox              []float64
	count, start      uint64
	media             string
}

type qualifiedValue struct {
	text string
	node *xmlNode
}

func (e *Engine) bind(ctx context.Context, parsed ParsedRequest) (request, error) {
	if err := ctx.Err(); err != nil {
		return request{}, err
	}
	wire := parsed.wire
	if wire.bodyBytes > e.limits.MaxQueryBytes {
		return request{}, owscore.Fail(owscore.TooLarge, "XML", "XML body exceeds the configured limit")
	}
	if err := parsed.params.CheckLimits(e.limits); err != nil {
		return request{}, err
	}
	return e.bindWire(ctx, wire, true)
}

// Handle has a catalog at hand and reports unknown types before invalid
// selection parameters. A standalone parse has already checked the selectors.
func (e *Engine) bindWire(ctx context.Context, wire wireRequest, parsed bool) (request, error) {
	op := wire.values["REQUEST"]
	if op == "" {
		return request{}, owscore.Missing("REQUEST")
	}
	if op == getCapabilities {
		if !parsed {
			return request{operation: op}, checkCapabilities(wire.values, false)
		}
		return request{operation: op}, nil
	}
	types, err := e.resolveTypes(wire.typeNames, wire)
	if err != nil {
		return request{}, err
	}
	if len(wire.aliases) > 0 {
		aliases, err := e.resolveTypes(wire.aliases, wire)
		if err != nil || (len(types) != 0 && !slices.Equal(types, aliases)) {
			return request{}, owscore.Invalid("TYPENAME")
		}
		types = aliases
	}
	if !parsed {
		if err := wire.validate(e.limits, e.maxCount); err != nil {
			return request{}, err
		}
	}
	if op == describeFeatureType {
		if len(types) == 0 {
			types = e.types
		}
		return request{operation: op, types: types}, nil
	}
	return e.featureRequest(ctx, wire, types, parsed)
}

func allowedParameters(op string) []string {
	allowed := []string{"SERVICE", "REQUEST", "VERSION"}
	switch op {
	case getCapabilities:
		return append(allowed, "ACCEPTVERSIONS", "ACCEPTFORMATS", "SECTIONS")
	case describeFeatureType:
		return append(allowed, "TYPENAMES", "TYPENAME", "NAMESPACES", "OUTPUTFORMAT")
	default:
		return append(allowed, "TYPENAMES", "TYPENAME", "NAMESPACES", "COUNT", "STARTINDEX", "RESULTTYPE", "OUTPUTFORMAT", "SRSNAME", "FILTER", "RESOURCEID", "BBOX")
	}
}

func readKVP(params kvp.Params, names []string) (wireRequest, error) {
	values := make(map[string]string)
	for key, all := range params.All() {
		if len(all) != 1 || all[0] == "" {
			return wireRequest{}, owscore.Invalid("QUERY")
		}
		values[key] = all[0]
	}
	values["REQUEST"] = operationName(values["REQUEST"])
	if err := checkBase(values); err != nil {
		return wireRequest{}, err
	}
	allowed := allowedParameters(values["REQUEST"])
	var extension FilterExtension
	var extensionConflict bool
	for key := range values {
		if slices.Contains(allowed, key) {
			continue
		}
		if values["REQUEST"] != getFeature || !slices.Contains(names, key) || strings.TrimSpace(values[key]) == "" {
			return wireRequest{}, owscore.Fail(owscore.InvalidParameter, "QUERY", "Unsupported WFS parameter")
		}
		if extension.Name != "" || extensionConflict {
			extensionConflict = true
			extension = FilterExtension{}
			continue
		}
		extension = FilterExtension{Name: key, Value: values[key]}
	}
	namespaces, err := parseNamespaces(values["NAMESPACES"])
	if err != nil {
		return wireRequest{}, err
	}
	return wireRequest{
		values: values, extension: extension, extensionConflict: extensionConflict, namespaces: namespaces,
		typeNames: kvpNames(values["TYPENAMES"]), aliases: kvpNames(values["TYPENAME"]),
	}, nil
}

func (w *wireRequest) readFilter() bool {
	values := w.values
	if rawFilter := strings.TrimSpace(values["FILTER"]); values["FILTER"] != "" {
		if strings.HasPrefix(rawFilter, "(") && strings.HasSuffix(rawFilter, ")") {
			rawFilter = strings.TrimSpace(rawFilter[1 : len(rawFilter)-1])
		}
		w.filterXML = rawFilter
		var err error
		w.filter, err = parseXML([]byte(rawFilter))
		if err != nil {
			return false
		}
	}
	return true
}

func (e *Engine) featureRequest(ctx context.Context, wire wireRequest, types []*featureType, parsed bool) (request, error) {
	if !slices.Contains(e.formats, wire.media) {
		return request{}, owscore.Invalid("OUTPUTFORMAT")
	}
	var ft *featureType
	if len(types) == 1 {
		ft = types[0]
	}
	// A standalone stage can allow more extensions than this catalog.
	if wire.extension.Name != "" && !e.stagePolicy.allows(wire.extension) {
		return request{}, owscore.Invalid("QUERY")
	}
	query := Query{Count: e.defaultCount, StartIndex: wire.start, FilterExtension: wire.extension}
	params := wire.values
	if params["COUNT"] != "" {
		if wire.count > e.maxCount {
			return request{}, owscore.Invalid("COUNT")
		}
		query.Count = wire.count
	}
	if params["RESULTTYPE"] == "hits" {
		query.Hits, query.Count, query.StartIndex = true, 0, 0
	}
	var err error
	if len(wire.ids) > 0 {
		ft, query.ResourceIDs, err = e.resourceIDs(ft, wire.ids, "RESOURCEID")
		if err != nil {
			return request{}, err
		}
	}
	if ft == nil {
		return request{}, owscore.Missing("TYPENAMES")
	}
	query.CollectionID = ft.id
	if srs := params["SRSNAME"]; srs != "" && !sameCRS(srs, ft.crs) {
		return request{}, owscore.Invalid("SRSNAME")
	}
	if !parsed {
		if err := wire.parseSelection(e.stagePolicy.crossingBBox); err != nil {
			return request{}, err
		}
	} else if !e.stagePolicy.crossingBBox && wire.bbox != nil && wire.bbox[0] > wire.bbox[2] {
		return request{}, owscore.Invalid("BBOX")
	}
	query.BBox = slices.Clone(wire.bbox)
	if wire.filter != nil {
		query.ResourceIDs, query.Filter, err = e.compileFilter(ctx, wire, ft)
		if err != nil {
			return request{}, err
		}
	}
	pageParams := make(url.Values, len(params)+2)
	for k, v := range params {
		pageParams.Set(k, v)
	}
	if wire.typeNames != nil && !pageParams.Has("TYPENAMES") {
		pageParams.Set("TYPENAMES", e.prefix+":"+ft.name)
	}
	if wire.filterXML != "" && !pageParams.Has("FILTER") {
		pageParams.Set("FILTER", wire.filterXML)
	}
	return request{operation: getFeature, media: wire.media, query: query, types: []*featureType{ft}, pageParams: pageParams}, nil
}

func (e *Engine) resolveTypes(names []qualifiedValue, wire wireRequest) ([]*featureType, error) {
	if len(names) > e.limits.MaxLayers {
		return nil, owscore.Invalid("TYPENAMES")
	}
	types := make([]*featureType, 0, len(names))
	for _, value := range names {
		name := e.resolveQName(value, wire.namespaces, true)
		ft := e.byName[name]
		if ft == nil || slices.Contains(types, ft) {
			return nil, owscore.Invalid("TYPENAMES")
		}
		types = append(types, ft)
	}
	return types, nil
}

func (e *Engine) resolveQName(value qualifiedValue, namespaces map[string]string, defaultNamespace bool) string {
	prefix, name, qualified := strings.Cut(strings.TrimSpace(value.text), ":")
	if !qualified {
		name, prefix = prefix, ""
	}
	if !ncName.MatchString(name) || (qualified && prefix == "") {
		return ""
	}
	if !qualified && !defaultNamespace {
		return name
	}
	if namespace, bound := value.node.namespace(prefix); bound {
		if namespace == e.namespace || (!qualified && namespace == "") {
			return name
		}
		return ""
	}
	if namespace, bound := namespaces[prefix]; bound {
		if namespace == e.namespace {
			return name
		}
		return ""
	}
	if !qualified || (value.node == nil && prefix == e.prefix) {
		return name
	}
	return ""
}

func (e *Engine) resourceIDs(ft *featureType, wireIDs []string, locator string) (*featureType, []string, error) {
	ids := make([]string, 0, len(wireIDs))
	seen := make(map[string]bool, len(wireIDs))
	for _, wireID := range wireIDs {
		typ, id := e.parseFeatureID(strings.TrimSpace(wireID))
		if typ == nil || (ft != nil && ft != typ) {
			return nil, nil, owscore.Invalid(locator)
		}
		ft = typ
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ft, ids, nil
}

func checkBase(values map[string]string) error {
	if values["SERVICE"] == "" {
		return owscore.Missing("SERVICE")
	}
	if !strings.EqualFold(values["SERVICE"], "WFS") {
		return owscore.Invalid("SERVICE")
	}
	switch values["REQUEST"] {
	case "":
		return owscore.Missing("REQUEST")
	case getCapabilities:
		return nil
	case describeFeatureType, getFeature:
		if values["VERSION"] == "" {
			return owscore.Missing("VERSION")
		}
		if values["VERSION"] != Version {
			return owscore.Invalid("VERSION")
		}
		return nil
	default:
		return owscore.Fail(owscore.UnsupportedOperation, "REQUEST", "Operation is unavailable for this service")
	}
}

func checkCapabilities(values map[string]string, rejectEmptyFormats bool) error {
	if raw := values["ACCEPTVERSIONS"]; raw != "" {
		compatible := false
		for item := range strings.SplitSeq(raw, ",") {
			version := strings.TrimSpace(item)
			if _, err := owscore.ParseVersion(version); err != nil {
				return owscore.Invalid("ACCEPTVERSIONS")
			}
			compatible = compatible || version == Version
		}
		if !compatible {
			return owscore.Fail(owscore.VersionMismatch, "ACCEPTVERSIONS", "Supported WFS version is 2.0.0")
		}
	} else if version := values["VERSION"]; version != "" && version != Version {
		return owscore.Fail(owscore.VersionMismatch, "VERSION", "Supported WFS version is 2.0.0")
	}
	if raw := values["ACCEPTFORMATS"]; raw != "" {
		compatible := false
		for value := range strings.SplitSeq(raw, ",") {
			value = strings.TrimSpace(value)
			if rejectEmptyFormats && value == "" {
				return owscore.Invalid("ACCEPTFORMATS")
			}
			compatible = compatible || xmlFormat(value)
		}
		if !compatible {
			return owscore.Invalid("ACCEPTFORMATS")
		}
	}
	if sections := values["SECTIONS"]; sections != "" && !strings.EqualFold(sections, "All") {
		return owscore.Invalid("SECTIONS")
	}
	return nil
}

func parseNamespaces(raw string) (map[string]string, error) {
	namespaces := make(map[string]string)
	for raw != "" {
		binding, ok := strings.CutPrefix(strings.TrimSpace(raw), "xmlns(")
		entry, suffix, end := strings.Cut(binding, ")")
		if !ok || !end {
			return nil, owscore.Invalid("NAMESPACES")
		}
		prefix, uri, qualified := strings.Cut(entry, ",")
		if !qualified {
			uri, prefix = prefix, ""
		}
		prefix, uri = strings.TrimSpace(prefix), strings.TrimSpace(uri)
		if (qualified && !namePattern.MatchString(prefix)) || !validNamespace(uri) || namespaces[prefix] != "" {
			return nil, owscore.Invalid("NAMESPACES")
		}
		namespaces[prefix] = uri
		if suffix = strings.TrimSpace(suffix); suffix == "" {
			break
		}
		raw, ok = strings.CutPrefix(suffix, ",")
		if !ok || raw == "" {
			return nil, owscore.Invalid("NAMESPACES")
		}
	}
	return namespaces, nil
}

func kvpNames(raw string) []qualifiedValue {
	if raw == "" {
		return nil
	}
	names := make([]qualifiedValue, 0, strings.Count(raw, ",")+1)
	for part := range strings.SplitSeq(raw, ",") {
		names = append(names, qualifiedValue{text: part})
	}
	return names
}

func parseBBox(raw string, allowCrossing bool) ([]float64, error) {
	parts := strings.Split(raw, ",")
	if len(parts) == 5 && sameCRS(strings.TrimSpace(parts[4]), common.CRS84) {
		raw, parts = strings.Join(parts[:4], ","), parts[:4]
	}
	if len(parts) != 4 {
		return nil, owscore.Invalid("BBOX")
	}
	for _, part := range parts {
		if !doublePattern.MatchString(part) {
			return nil, owscore.Invalid("BBOX")
		}
	}
	bbox, err := common.ParseBBox(raw, true)
	if err != nil || !allowCrossing && bbox[0] > bbox[2] {
		return nil, owscore.Invalid("BBOX")
	}
	return bbox, nil
}

func sameCRS(input, canonical string) bool {
	if input == canonical {
		return true
	}
	if canonical == common.CRS84 {
		return input == "CRS:84" || input == "OGC:CRS84" || input == "urn:ogc:def:crs:OGC:1.3:CRS84" || input == "urn:ogc:def:crs:OGC::CRS84"
	}
	return input == "OGC:CRS84h" || input == "urn:ogc:def:crs:OGC::CRS84h"
}

func featureFormat(raw string) string {
	if raw == "" {
		return GML32
	}
	media, params, err := mime.ParseMediaType(raw)
	if err != nil {
		return ""
	}
	switch media {
	case "application/gml+xml":
		if len(params) == 0 || len(params) == 1 && params["version"] == "3.2" {
			return GML32
		}
	case xmlMedia, "text/xml":
		if len(params) == 1 && params["subtype"] == "gml/3.2" {
			return GML32
		}
	case common.GeoJSON, common.JSON:
		if len(params) == 0 {
			return common.GeoJSON
		}
	}
	return ""
}

func xmlFormat(raw string) bool {
	media, params, err := mime.ParseMediaType(raw)
	return err == nil && (media == xmlMedia || media == "text/xml") && (len(params) == 0 || len(params) == 1 && strings.EqualFold(params["charset"], "utf-8"))
}

func operationName(raw string) string {
	for _, op := range []string{getCapabilities, describeFeatureType, getFeature} {
		if strings.EqualFold(op, raw) {
			return op
		}
	}
	return raw
}
