package features

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/mapseekai/ogc-api/common"
)

// Output validation checks representation structure, not topology or the
// correctness of a coordinate operation. Properties remain provider-defined;
// the reader must transform every geometry-valued property, not just geometry.
func validateOutputGeometry(raw json.RawMessage, crs *common.CRS, depth int, strict bool) error {
	if depth > 32 {
		return fmt.Errorf("provider geometry nesting exceeds limit")
	}
	var geometry struct {
		Type        string            `json:"type"`
		Coordinates json.RawMessage   `json:"coordinates"`
		Geometries  []json.RawMessage `json:"geometries"`
		BBox        json.RawMessage   `json:"bbox"`
	}
	if err := json.Unmarshal(raw, &geometry); err != nil {
		return fmt.Errorf("provider returned invalid geometry: %w", err)
	}
	if geometry.BBox != nil {
		var bbox []float64
		if err := json.Unmarshal(geometry.BBox, &bbox); err != nil || strict && bytes.Contains(geometry.BBox, []byte("null")) {
			return fmt.Errorf("provider geometry bbox must contain only numbers")
		}
		var err error
		if strict && *crs == (common.CRS{}) {
			*crs = geographicCRS(len(bbox) / 2)
		}
		if bbox != nil {
			err = crs.ValidateBBox(bbox)
		}
		if err != nil {
			return fmt.Errorf("provider geometry bbox: %w", err)
		}
	}
	if geometry.Type == "GeometryCollection" {
		if geometry.Geometries == nil {
			return fmt.Errorf("provider geometry collection has no geometries array")
		}
		for _, member := range geometry.Geometries {
			if err := validateOutputGeometry(member, crs, depth+1, strict); err != nil {
				return err
			}
		}
		return nil
	}
	levels := map[string]int{"Point": 0, "MultiPoint": 1, "LineString": 1, "MultiLineString": 2, "Polygon": 2, "MultiPolygon": 3}
	level, ok := levels[geometry.Type]
	if !ok {
		return fmt.Errorf("provider returned an unsupported geometry type")
	}
	kind := ""
	if strict {
		kind = geometry.Type
	}
	return validateOutputCoordinates(geometry.Coordinates, level, crs, true, kind)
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
			var first, last []float64
			if len(values) < 4 || json.Unmarshal(values[0], &first) != nil ||
				json.Unmarshal(values[len(values)-1], &last) != nil || !slices.Equal(first, last) {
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
	position := [3]float64{}
	for i, value := range values {
		number := bytes.TrimSpace(value)
		if len(number) == 0 || !(number[0] == '-' || number[0] >= '0' && number[0] <= '9') {
			return fmt.Errorf("provider geometry coordinate must be a finite number")
		}
		if err := json.Unmarshal(number, &position[i]); err != nil || math.IsNaN(position[i]) || math.IsInf(position[i], 0) {
			return fmt.Errorf("provider geometry coordinate must be a finite number")
		}
	}
	if crs.Geographic {
		longitude, latitude := 0, 1
		if crs.AxisOrder == common.YX {
			longitude, latitude = 1, 0
		}
		if position[longitude] < -180 || position[longitude] > 180 || position[latitude] < -90 || position[latitude] > 90 {
			return fmt.Errorf("provider geometry coordinates outside geographic CRS range")
		}
	}
	return nil
}

func geographicCRS(dimensions int) common.CRS {
	uri := common.CRS84
	if dimensions == 3 {
		uri = common.CRS84h
	}
	crs, _ := common.CRSByURI(uri)
	return crs
}
