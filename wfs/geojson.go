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
	// ArrayElementType. JSONKindArray is independent of this option.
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

func (ft *featureType) configureRawFields(fields map[string]RawGeoJSONField, policy *RawFeaturePolicy) error {
	if fields == nil {
		return nil
	}
	if policy == nil {
		return fmt.Errorf("raw GeoJSON fields require RawFeatures")
	}
	ft.rawFields = make(map[string]RawGeoJSONField, len(fields))
	for name, rule := range fields {
		if !validID(name) || rule == (RawGeoJSONField{}) || rule.Type != "" && schemaType(rule.Type) == "" {
			return fmt.Errorf("invalid raw GeoJSON field %q", name)
		}
		if rule.ArrayElementType != "" && (!policy.AllowArrayProperties || schemaType(rule.ArrayElementType) == "") {
			return fmt.Errorf("invalid raw GeoJSON array field %q", name)
		}
		switch rule.JSONKind {
		case "":
		case JSONKindObject, JSONKindArray, JSONKindScalar:
			if rule.Type != "" || rule.ArrayElementType != "" {
				return fmt.Errorf("conflicting raw GeoJSON field rules for %q", name)
			}
		default:
			return fmt.Errorf("invalid raw GeoJSON kind for %q", name)
		}
		ft.rawFields[name] = rule
	}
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
		if kind := ft.rawFields[name].JSONKind; kind != "" {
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

// The complete feature has already passed jsonutil.Decode. RawMessage
// starts at the first token, so no numeric conversion or second scan is needed.
func (k JSONKind) accepts(value json.RawMessage) bool {
	switch value[0] {
	case 'n':
		return true
	case '{':
		return k == JSONKindObject
	case '[':
		return k == JSONKindArray
	default:
		return k == JSONKindScalar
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
