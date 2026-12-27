package wfs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
)

const maxGeometryDepth = 16

type geometry struct {
	name      string
	positions [][]ordinate
	rings     []linearRing
	members   []geometry
}

type linearRing [][]ordinate

// UnmarshalJSON compares the original endpoints before binary rounding can hide an open ring.
func (r *linearRing) UnmarshalJSON(ring []byte) error {
	if err := json.Unmarshal(ring, (*[][]ordinate)(r)); err != nil {
		return err
	}
	positions := *r
	if len(positions) < 4 || len(positions[0]) == 0 || len(positions[len(positions)-1]) == 0 {
		return fmt.Errorf("invalid GeoJSON polygon ring")
	}
	// Valid positions are flat arrays of numbers. The first closing and last
	// opening brackets inside the ring delimit the two original endpoints.
	inner := ring[1 : len(ring)-1]
	first := inner[:bytes.IndexByte(inner, ']')+1]
	last := inner[bytes.LastIndexByte(inner, '['):]
	if !jsonutil.EqualPosition(first, last) {
		return fmt.Errorf("invalid GeoJSON polygon ring")
	}
	return nil
}

type ordinate = jsonutil.Ordinate

func decodeGeometry(raw json.RawMessage, dimensions, depth int, allowEmptyPoint bool) (geometry, error) {
	if raw == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return geometry{}, nil
	}
	if depth > maxGeometryDepth {
		return geometry{}, fmt.Errorf("GeoJSON geometry nesting exceeds limit")
	}
	var object map[string]json.RawMessage
	var kind string
	if json.Unmarshal(raw, &object) != nil || json.Unmarshal(object["type"], &kind) != nil || object["crs"] != nil {
		return geometry{}, fmt.Errorf("invalid GeoJSON geometry")
	}
	if err := validateGeoJSONBBox(object["bbox"], dimensions); err != nil {
		return geometry{}, err
	}
	if kind != "GeometryCollection" {
		if object["geometries"] != nil {
			return geometry{}, fmt.Errorf("unexpected GeoJSON geometries member")
		}
		return decodeCoordinates(kind, object["coordinates"], dimensions, allowEmptyPoint)
	}
	var children []json.RawMessage
	if object["coordinates"] != nil || json.Unmarshal(object["geometries"], &children) != nil || children == nil {
		return geometry{}, fmt.Errorf("invalid GeoJSON geometry collection")
	}
	shape := geometry{name: "MultiGeometry", members: make([]geometry, 0, len(children))}
	for _, child := range children {
		member, err := decodeGeometry(child, dimensions, depth+1, false)
		if err != nil {
			return geometry{}, err
		}
		if member.name == "" {
			return geometry{}, fmt.Errorf("null member in a GeoJSON geometry collection")
		}
		shape.members = append(shape.members, member)
	}
	return shape, nil
}

func decodeCoordinates(kind string, raw json.RawMessage, dimensions int, allowEmptyPoint bool) (geometry, error) {
	shape := geometry{name: kind}
	switch kind {
	case "Point":
		var position []ordinate
		if err := json.Unmarshal(raw, &position); err != nil {
			return geometry{}, fmt.Errorf("invalid GeoJSON point")
		}
		if allowEmptyPoint && position != nil && len(position) == 0 {
			return shape, nil
		}
		if !validPosition(position, dimensions) {
			return geometry{}, fmt.Errorf("invalid GeoJSON point")
		}
		shape.positions = [][]ordinate{position}
	case "LineString":
		if err := json.Unmarshal(raw, &shape.positions); err != nil || !validPositions(shape.positions, dimensions, 2) {
			return geometry{}, fmt.Errorf("invalid GeoJSON line string")
		}
	case "Polygon":
		if err := json.Unmarshal(raw, &shape.rings); err != nil || len(shape.rings) == 0 {
			return geometry{}, fmt.Errorf("invalid GeoJSON polygon")
		}
		for _, ring := range shape.rings {
			if !validPositions(ring, dimensions, 4) {
				return geometry{}, fmt.Errorf("invalid GeoJSON polygon ring")
			}
		}
	case "MultiPoint", "MultiLineString", "MultiPolygon":
		memberKind := "Point"
		switch kind {
		case "MultiLineString":
			shape.name, memberKind = "MultiCurve", "LineString"
		case "MultiPolygon":
			shape.name, memberKind = "MultiSurface", "Polygon"
		}
		var children []json.RawMessage
		if err := json.Unmarshal(raw, &children); err != nil || children == nil {
			return geometry{}, fmt.Errorf("invalid GeoJSON multi-geometry coordinates")
		}
		shape.members = make([]geometry, 0, len(children))
		for _, child := range children {
			member, err := decodeCoordinates(memberKind, child, dimensions, false)
			if err != nil {
				return geometry{}, err
			}
			shape.members = append(shape.members, member)
		}
	default:
		return geometry{}, fmt.Errorf("unsupported GeoJSON geometry type")
	}
	return shape, nil
}

func (g geometry) write(w *xmlutil.Writer, ft *featureType, rootID string, serial *uint64) {
	w.Start("gml:"+g.name, xmlutil.A("gml:id", ft.nextGeometryID(rootID, serial)), xmlutil.A("srsName", ft.label))
	switch g.name {
	case "Point":
		writePositions(w, "gml:pos", g.positions, ft.dimensions)
	case "LineString":
		writePositions(w, "gml:posList", g.positions, ft.dimensions)
	case "Polygon":
		for i, ring := range g.rings {
			boundary := "gml:interior"
			if i == 0 {
				boundary = "gml:exterior"
			}
			w.Start(boundary)
			w.Start("gml:LinearRing", xmlutil.A("gml:id", ft.nextGeometryID(rootID, serial)))
			writePositions(w, "gml:posList", ring, ft.dimensions)
			w.End()
			w.End()
		}
	default:
		memberName := "gml:geometryMember"
		switch g.name {
		case "MultiPoint":
			memberName = "gml:pointMember"
		case "MultiCurve":
			memberName = "gml:curveMember"
		case "MultiSurface":
			memberName = "gml:surfaceMember"
		}
		for _, child := range g.members {
			w.Start(memberName)
			child.write(w, ft, rootID, serial)
			w.End()
		}
	}
	w.End()
}

func writePositions(w *xmlutil.Writer, tag string, positions [][]ordinate, dimensions int) {
	w.Start(tag, xmlutil.A("srsDimension", strconv.Itoa(dimensions)))
	for i, position := range positions {
		for j, value := range position {
			if i != 0 || j != 0 {
				w.Text(" ")
			}
			w.Text(numberText(value.Value))
		}
	}
	w.End()
}

func validPositions(positions [][]ordinate, dimensions, minPositions int) bool {
	if len(positions) < minPositions {
		return false
	}
	for _, position := range positions {
		if !validPosition(position, dimensions) {
			return false
		}
	}
	return true
}

func validPosition(position []ordinate, dimensions int) bool {
	return len(position) == dimensions && position[0].Within(180) && position[1].Within(90)
}

func (ft *featureType) nextGeometryID(feature string, serial *uint64) string {
	prefix := "g_"
	if ft.geometryPrefix != "" {
		prefix = ft.geometryPrefix + "."
	}
	id := prefix + feature + "." + strconv.FormatUint(*serial, 10)
	*serial = *serial + 1
	return id
}
