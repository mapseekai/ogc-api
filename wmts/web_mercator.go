package wmts

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/internal/xmlutil"
)

const (
	mercatorHalfWorld    = math.Pi * 6378137
	googleMapsCompatible = "http://www.opengis.net/def/wkss/OGC/1.0/GoogleMapsCompatible"
)

// WebMercatorOptions selects an inclusive range of absolute EPSG:3857 zoom levels.
// TileSize must be 256 or 512 pixels. The world width in pixels must fit in a
// uint64, limiting MaxZoom to 55 or 54 respectively. MinZoom must be nonnegative.
type WebMercatorOptions struct {
	MinZoom, MaxZoom int
	TileSize         int
	// MatrixIDs supplies one distinct, nonblank XML text identifier per zoom,
	// starting at MinZoom. Tabs and line breaks are invalid. A nil slice selects
	// decimal zoom numbers.
	MatrixIDs []string
}

// NewWebMercator builds a global, top-left origin matrix set and its identifiers
// in increasing zoom order. Use the same key in Catalog.MatrixSets and
// CapabilitiesMetadata.MatrixOrder. The caller owns both results. The function
// does not retain or modify the input slice.
func NewWebMercator(o WebMercatorOptions) (MatrixSet, []string, error) {
	if o.TileSize != 256 && o.TileSize != 512 {
		return MatrixSet{}, nil, fmt.Errorf("tile size for Web Mercator must be 256 or 512 pixels")
	}
	size := uint64(o.TileSize)
	if o.MinZoom < 0 || o.MaxZoom < o.MinZoom || o.MaxZoom >= 64 || size > math.MaxUint64>>o.MaxZoom {
		return MatrixSet{}, nil, fmt.Errorf("invalid Web Mercator zoom range %d to %d for %d-pixel tiles", o.MinZoom, o.MaxZoom, size)
	}
	n := o.MaxZoom - o.MinZoom + 1
	if o.MatrixIDs != nil && len(o.MatrixIDs) != n {
		return MatrixSet{}, nil, fmt.Errorf("expected %d Web Mercator matrix identifiers", n)
	}

	set := MatrixSet{CRS: "urn:ogc:def:crs:EPSG::3857", Matrices: make(map[string]Matrix, n)}
	// OGC 17-083r4 Table C.4 defines GoogleMapsCompatible scales for zooms 0–24.
	if size == 256 && o.MaxZoom <= 24 {
		set.WellKnownScaleSet = googleMapsCompatible
	}
	order := make([]string, n)
	for i := range order {
		z := o.MinZoom + i
		id := strconv.Itoa(z)
		if o.MatrixIDs != nil {
			id = o.MatrixIDs[i]
			if strings.TrimSpace(id) == "" || !xmlutil.ValidText(id) || strings.ContainsAny(id, "\r\n\t") {
				return MatrixSet{}, nil, fmt.Errorf("invalid Web Mercator matrix identifier at zoom %d", z)
			}
			if _, exists := set.Matrices[id]; exists {
				return MatrixSet{}, nil, fmt.Errorf("duplicate Web Mercator matrix identifier at zoom %d", z)
			}
		}
		order[i] = id
		side := uint64(1) << z
		set.Matrices[id] = Matrix{
			ScaleDenominator: 2 * mercatorHalfWorld / (float64(side*size) * 0.00028),
			TopLeftCorner:    [2]float64{-mercatorHalfWorld, mercatorHalfWorld},
			TileWidth:        size,
			TileHeight:       size,
			MatrixWidth:      side,
			MatrixHeight:     side,
		}
	}
	return set, order, nil
}
