package features

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
)

// Output validation checks representation structure, not topology or the
// correctness of a coordinate operation. Properties remain provider-defined;
// the reader must transform every geometry-valued property, not just geometry.
func validateOutputGeometry(raw json.RawMessage, crs *common.CRS, depth int, strict, declared bool) error {
	if depth > 32 {
		return fmt.Errorf("provider geometry nesting exceeds limit")
	}
	geometry, err := geometryMembers(raw, declared)
	if err != nil {
		return fmt.Errorf("provider returned invalid geometry: %w", err)
	}
	if rawBBox := geometry.bbox; rawBBox != nil {
		var bbox []json.RawMessage
		if err := json.Unmarshal(rawBBox, &bbox); err != nil || bbox == nil {
			return fmt.Errorf("provider geometry bbox must contain only numbers")
		}
		if strict && *crs == (common.CRS{}) {
			*crs = geographicCRS(len(bbox) / 2)
		}
		err := jsonutil.CheckBounds(bbox, longitudeAxis(*crs))
		if err != nil && err != jsonutil.ErrBounds {
			return fmt.Errorf("provider geometry bbox must contain only numbers: %w", err)
		}
		if err != nil || len(bbox) != 2*crs.Dimensions {
			return fmt.Errorf("provider geometry bbox: %w", common.Invalid("bbox"))
		}
	}
	typ := geometry.kind
	var members []json.RawMessage
	if data := geometry.geometries; data != nil {
		if err := json.Unmarshal(data, &members); err != nil {
			return fmt.Errorf("provider returned invalid geometries: %w", err)
		}
	}
	if typ == "GeometryCollection" {
		if members == nil {
			return fmt.Errorf("provider geometry collection has no geometries array")
		}
		for _, member := range members {
			if err := validateOutputGeometry(member, crs, depth+1, strict, declared); err != nil {
				return err
			}
		}
		return nil
	}
	levels := map[string]int{"Point": 0, "MultiPoint": 1, "LineString": 1, "MultiLineString": 2, "Polygon": 2, "MultiPolygon": 3}
	level, ok := levels[typ]
	if !ok {
		return fmt.Errorf("provider returned an unsupported geometry type")
	}
	kind := ""
	if strict {
		kind = typ
	}
	return validateOutputCoordinates(geometry.coordinates, level, crs, true, kind)
}

// GeoJSON is emitted as supplied. Struct decoding folds case and map decoding
// keeps the last duplicate, either of which can hide a bbox from validation.
func geometryMembers(raw json.RawMessage, declared bool) (geometryFields, error) {
	var fields geometryFields
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return fields, fmt.Errorf("expected a geometry object")
	}
	var hasType bool
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return fields, fmt.Errorf("invalid geometry member")
		}
		if declared && key == "crs" {
			return fields, fmt.Errorf("geometry must not override the declared CRS")
		}
		var target *json.RawMessage
		switch key {
		case "type":
			if hasType {
				return fields, fmt.Errorf("duplicate geometry member")
			}
			hasType = true
			if err := decoder.Decode(&fields.kind); err != nil {
				return fields, err
			}
			continue
		case "bbox":
			target = &fields.bbox
		case "coordinates":
			target = &fields.coordinates
		case "geometries":
			target = &fields.geometries
		default:
			var discard json.RawMessage
			target = &discard
		}
		if *target != nil {
			return fields, fmt.Errorf("duplicate geometry member")
		}
		if err := decoder.Decode(target); err != nil {
			return fields, err
		}
	}
	if _, err := decoder.Token(); err != nil || len(bytes.TrimSpace(raw[decoder.InputOffset():])) != 0 {
		return fields, fmt.Errorf("invalid end of geometry object")
	}
	return fields, nil
}

type geometryFields struct {
	kind                          string
	bbox, coordinates, geometries json.RawMessage
}

func validateOutputCoordinates(raw json.RawMessage, level int, crs *common.CRS, root bool, kind string) error {
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return fmt.Errorf("provider geometry coordinates must be arrays")
	}
	// RFC 7946 permits an empty coordinates member, not an empty nested
	// position/ring. Each GeometryCollection member starts a new geometry root.
	if len(values) == 0 {
		if !root {
			return fmt.Errorf("provider geometry has empty nested coordinates")
		}
		return nil
	}
	if level == 1 {
		switch kind {
		case "LineString", "MultiLineString":
			if len(values) < 2 {
				return fmt.Errorf("provider line requires at least two positions")
			}
		case "Polygon", "MultiPolygon":
			if len(values) < 4 || !jsonutil.EqualPosition(values[0], values[len(values)-1]) {
				return fmt.Errorf("provider ring requires at least four positions and identical endpoints")
			}
		}
	}
	if level > 0 {
		for _, value := range values {
			if err := validateOutputCoordinates(value, level-1, crs, false, kind); err != nil {
				return err
			}
		}
		return nil
	}
	if *crs == (common.CRS{}) {
		*crs = geographicCRS(len(values))
	}
	if len(values) != crs.Dimensions {
		return fmt.Errorf("provider geometry coordinate dimension differs from output CRS")
	}
	var position [3]jsonutil.Ordinate
	for i, value := range values {
		if err := position[i].UnmarshalJSON(value); err != nil {
			return fmt.Errorf("provider geometry coordinate: %w", err)
		}
	}
	if lon := longitudeAxis(*crs); lon >= 0 && (!position[lon].Within(180) || !position[1-lon].Within(90)) {
		return fmt.Errorf("provider geometry coordinates outside geographic CRS range")
	}
	return nil
}

func longitudeAxis(crs common.CRS) int {
	if !crs.Geographic {
		return -1
	}
	if crs.AxisOrder == common.YX {
		return 1
	}
	return 0
}

func geographicCRS(dimensions int) common.CRS {
	uri := common.CRS84
	if dimensions == 3 {
		uri = common.CRS84h
	}
	crs, _ := common.CRSByURI(uri)
	return crs
}
