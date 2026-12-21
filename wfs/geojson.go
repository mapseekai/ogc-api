package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mapseekai/ogc-api/owscore"
)

// RawFeaturePolicy accepts GeoJSON features as the only source of geometry
// and properties. Each feature still needs its internal Reader ID and a
// matching public GeoJSON ID. The zero policy requires non-null geometry
// with the collection's declared dimensions and an object of declared fields.
type RawFeaturePolicy struct {
	// AllowNullGeometry permits an explicit null geometry.
	AllowNullGeometry bool
	// AllowMixedDimensions permits 2D and 3D features on the same page.
	// Positions within each geometry must have a consistent dimension.
	AllowMixedDimensions bool
	// AllowArrayProperties permits one-dimensional arrays of nullable values
	// of the declared field type. Nested arrays and objects remain invalid.
	AllowArrayProperties bool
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
	if _, err := decodeGeometry(raw, dimensions, 0); err != nil {
		if !p.AllowMixedDimensions {
			return 0, err
		}
		if dimensions == 2 {
			dimensions = 3
		} else {
			dimensions = 2
		}
		if _, err := decodeGeometry(raw, dimensions, 0); err != nil {
			return 0, err
		}
	}
	var properties map[string]json.RawMessage
	if json.Unmarshal(object["properties"], &properties) != nil || properties == nil {
		return 0, fmt.Errorf("GeoJSON properties must be an object")
	}
	for name, value := range properties {
		field, ok := ft.byProperty[ft.publicFields[name]]
		if !ok {
			return 0, fmt.Errorf("WFS provider returned an undeclared field")
		}
		if p.AllowArrayProperties && value[0] == '[' {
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
