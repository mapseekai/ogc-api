package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/owscore"
)

const (
	// JSONKindObject permits a JSON object, including all nested members.
	JSONKindObject JSONKind = "object"
	// JSONKindArray permits a JSON array, including nested arrays and objects.
	JSONKindArray JSONKind = "array"
	// JSONKindScalar permits a JSON string, boolean or number. Number tokens
	// retain their spelling and need not fit in a float64.
	JSONKindScalar JSONKind = "scalar"
	// JSONKindObjectOrArray permits JSON objects and arrays.
	JSONKindObjectOrArray JSONKind = "object|array"
	// JSONKindObjectOrScalar permits JSON objects and scalars.
	JSONKindObjectOrScalar JSONKind = "object|scalar"
	// JSONKindArrayOrScalar permits JSON arrays and scalars.
	JSONKindArrayOrScalar JSONKind = "array|scalar"
	// JSONKindAny permits every JSON value.
	JSONKindAny JSONKind = "object|array|scalar"
)

// JSONKind constrains the outer shape of a nullable raw GeoJSON property.
// The zero value selects the typed rules of RawGeoJSONField.
type JSONKind string

// RawFeaturePolicy accepts GeoJSON features as the only source of geometry
// and properties. Each feature still needs its internal Reader ID and a
// matching public GeoJSON ID. The zero policy requires non-null geometry
// with the collection's declared dimensions and an object of declared fields.
type RawFeaturePolicy struct {
	// AllowNullGeometry permits an explicit null geometry.
	AllowNullGeometry bool
	// AllowEmptyPoint permits a top-level Point with an empty coordinates
	// array. It does not permit null geometry or null coordinates.
	AllowEmptyPoint bool
	// AllowMixedDimensions permits 2D and 3D features on the same page.
	// Positions within each geometry must have a consistent dimension.
	AllowMixedDimensions bool
	// AllowArrayProperties permits one-dimensional arrays of nullable values
	// of the declared field type. With RawGeoJSONFields, this option enables
	// ArrayElementType. JSONKind rules are independent of this option.
	AllowArrayProperties bool
}

// RawGeoJSONField declares a nullable GeoJSON property. Set Type to allow a
// scalar and ArrayElementType to allow a one-dimensional array of nullable
// elements. Both use the scalar types of Field. ArrayElementType requires
// RawFeaturePolicy.AllowArrayProperties. Set JSONKind instead to authorize
// a complete JSON value by shape. At least one rule is required.
type RawGeoJSONField struct {
	Type             cql2.Type
	ArrayElementType cql2.Type
	// JSONKind excludes Type and ArrayElementType. It authorizes all nested
	// contents within the feature and page byte limits. The complete feature
	// must have unique keys in each object and nesting depth at most 64
	// (feature root at depth 0).
	JSONKind JSONKind
}

func (ft *featureType) configureRawFields(collection Collection, policy *RawFeaturePolicy) error {
	fields, extra := collection.RawGeoJSONFields, collection.RawGeoJSONExtraField
	if fields == nil && extra == nil {
		return nil
	}
	if policy == nil {
		return fmt.Errorf("raw GeoJSON fields require RawFeatures")
	}
	if fields == nil {
		return fmt.Errorf("raw GeoJSON extra field approval requires RawGeoJSONFields")
	}
	ft.rawFields = make(map[string]RawGeoJSONField, len(fields))
	for name, rule := range fields {
		if !validID(name) || rule == (RawGeoJSONField{}) || rule.Type != "" && schemaType(rule.Type) == "" {
			return fmt.Errorf("invalid raw GeoJSON field %q", name)
		}
		if rule.ArrayElementType != "" && (!policy.AllowArrayProperties || schemaType(rule.ArrayElementType) == "") {
			return fmt.Errorf("invalid raw GeoJSON array field %q", name)
		}
		if kind := rule.JSONKind; kind != "" {
			if !kind.valid() {
				return fmt.Errorf("invalid raw GeoJSON kind for %q", name)
			}
			if rule.Type != "" || rule.ArrayElementType != "" {
				return fmt.Errorf("conflicting raw GeoJSON field rules for %q", name)
			}
		}
		ft.rawFields[name] = rule
	}
	ft.rawExtraField = extra
	return nil
}

func (e *Engine) mapGeoJSONID(ctx context.Context, ft *featureType, id string) (string, error) {
	mapped, err := e.geoJSONID(ctx, ft.id, id)
	if err != nil {
		return "", &owscore.Error{Kind: owscore.Internal, Message: "The service could not complete the request", Cause: err}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !validID(mapped) {
		return "", fmt.Errorf("invalid public GeoJSON ID")
	}
	// A generated ResourceId must not point at a different feature.
	if bound, original := e.parseFeatureID(strings.TrimSpace(mapped)); bound != nil && (bound != ft || original != id) {
		return "", fmt.Errorf("public GeoJSON ID conflicts with WFS ResourceId")
	}
	return mapped, nil
}

func (p RawFeaturePolicy) validate(ctx context.Context, object map[string]json.RawMessage, ft *featureType) (int, error) {
	raw := object["geometry"]
	dimensions := ft.dimensions
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) && !p.AllowNullGeometry {
		return 0, fmt.Errorf("missing or null GeoJSON geometry")
	}
	if _, err := decodeGeometry(raw, dimensions, 0, p.AllowEmptyPoint); err != nil {
		if !p.AllowMixedDimensions {
			return 0, err
		}
		if dimensions == 2 {
			dimensions = 3
		} else {
			dimensions = 2
		}
		if _, err := decodeGeometry(raw, dimensions, 0, p.AllowEmptyPoint); err != nil {
			return 0, err
		}
	}
	var properties map[string]json.RawMessage
	if json.Unmarshal(object["properties"], &properties) != nil || properties == nil {
		return 0, fmt.Errorf("GeoJSON properties must be an object")
	}
	for name, value := range properties {
		rule, declared := ft.rawFields[name]
		kind := rule.JSONKind
		if !declared && ft.rawExtraField != nil && validID(name) {
			kind = ft.rawExtraField(ctx, name)
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			if !kind.valid() {
				return 0, fmt.Errorf("unexpected raw GeoJSON property %q", name)
			}
		}
		if kind != "" {
			if !kind.accepts(value) {
				return 0, fmt.Errorf("unexpected raw GeoJSON value for %q", name)
			}
			continue
		}
		array := value[0] == '['
		field, ok := ft.rawField(name, array)
		if !ok || array && !p.AllowArrayProperties {
			return 0, fmt.Errorf("unexpected raw GeoJSON property %q", name)
		}
		if array {
			decoder := json.NewDecoder(bytes.NewReader(value))
			if _, err := decoder.Token(); err != nil {
				return 0, err
			}
			for decoder.More() {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				var element json.RawMessage
				if err := decoder.Decode(&element); err != nil {
					return 0, err
				}
				if _, err := prepareProperty(field, element); err != nil {
					return 0, err
				}
			}
		} else if _, err := prepareProperty(field, value); err != nil {
			return 0, err
		}
	}
	return dimensions, nil
}

func (k JSONKind) valid() bool {
	switch k {
	case JSONKindObject, JSONKindArray, JSONKindScalar, JSONKindObjectOrArray, JSONKindObjectOrScalar, JSONKindArrayOrScalar, JSONKindAny:
		return true
	default:
		return false
	}
}

// The complete feature has already passed jsonutil.Decode. RawMessage
// starts at the first token, so no numeric conversion or second scan is needed.
func (k JSONKind) accepts(value json.RawMessage) bool {
	if k == JSONKindAny || value[0] == 'n' {
		return true
	}
	switch value[0] {
	case '{':
		return k == JSONKindObject || k == JSONKindObjectOrArray || k == JSONKindObjectOrScalar
	case '[':
		return k == JSONKindArray || k == JSONKindObjectOrArray || k == JSONKindArrayOrScalar
	default:
		return k == JSONKindScalar || k == JSONKindObjectOrScalar || k == JSONKindArrayOrScalar
	}
}

// A nil projection inherits the output field, including its numeric policy.
// An explicit projection replaces it even when the map is empty.
func (ft *featureType) rawField(name string, array bool) (Field, bool) {
	if ft.rawFields == nil {
		field, ok := ft.byProperty[ft.publicFields[name]]
		return field, ok
	}
	rule, ok := ft.rawFields[name]
	typ := rule.Type
	if array {
		typ = rule.ArrayElementType
	}
	// prepareProperty accepts null for every declared field. An array-only
	// field has no scalar type, so other scalar values still fail.
	return Field{Name: name, Type: typ}, ok && (!array || typ != "")
}
