package wfs

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/kvp"
)

// XML 1.0, fifth edition, NameStartChar and NameChar excluding colon.
const ncStart = `A-Z_a-z\x{C0}-\x{D6}\x{D8}-\x{F6}\x{F8}-\x{2FF}\x{370}-\x{37D}\x{37F}-\x{1FFF}\x{200C}-\x{200D}\x{2070}-\x{218F}\x{2C00}-\x{2FEF}\x{3001}-\x{D7FF}\x{F900}-\x{FDCF}\x{FDF0}-\x{FFFD}\x{10000}-\x{EFFFF}`

// Publication sets public XML names and CRS labels for a collection. New copies
// the configuration. The zero value retains XMLName, generated IDs, the native
// CRS label and the collection ID fallback for an empty title.
type Publication struct {
	// TypeName and FieldNames override XMLName. FieldNames maps original
	// Reader names to unique XML local names. "geometry" is reserved.
	TypeName   string
	FieldNames map[string]string
	// FeatureIDPrefix publishes prefix.ReaderID as the GML ID. The result
	// must be an NCName. GeometryIDPrefix publishes prefix.FeatureID.index.
	// Prefixes cannot contain dots or start with f_ or g_.
	FeatureIDPrefix, GeometryIDPrefix string
	// EncodedIDCollection replaces the type name in f_<name>.<encoded ID>.
	// The suffix remains the canonical unpadded base64url of the Reader ID.
	// The complete ID must be an NCName. The collection token cannot refer
	// to another collection or be combined with FeatureIDPrefix.
	EncodedIDCollection string
	// CRS and OtherCRS are equivalent labels for the declared dimension.
	// They do not request coordinate conversion or change axis order.
	CRS                string
	OtherCRS           []string
	PreserveEmptyTitle bool
}

var ncName = regexp.MustCompile(`^[` + ncStart + `][` + ncStart + `0-9.\x{B7}\x{300}-\x{36F}\x{203F}-\x{2040}-]*$`)

func publicName(name string) bool {
	return validID(name) && ncName.MatchString(name) && !strings.HasPrefix(strings.ToLower(name), "xml")
}

func (ft *featureType) publish(p Publication) error {
	if p.TypeName != "" {
		if !publicName(p.TypeName) {
			return fmt.Errorf("invalid WFS type name %q", p.TypeName)
		}
		ft.name = p.TypeName
	}
	for _, prefix := range []string{p.FeatureIDPrefix, p.GeometryIDPrefix} {
		if prefix != "" && (!publicName(prefix) || strings.Contains(prefix, ".") || strings.HasPrefix(prefix, "f_") || strings.HasPrefix(prefix, "g_")) {
			return fmt.Errorf("invalid WFS ID prefix %q", prefix)
		}
	}
	ft.featurePrefix, ft.geometryPrefix = p.FeatureIDPrefix, p.GeometryIDPrefix
	if name := p.EncodedIDCollection; name != "" {
		if p.FeatureIDPrefix != "" || !validID(name) || !ncName.MatchString("f_"+name) {
			return fmt.Errorf("invalid WFS encoded ID collection %q", name)
		}
		ft.encodedIDCollection = name
	}
	ft.label = ft.crs
	if p.CRS != "" {
		if !sameCRS(p.CRS, ft.crs) {
			return fmt.Errorf("incompatible WFS CRS label %q", p.CRS)
		}
		ft.label = p.CRS
	}
	seen := map[string]bool{ft.label: true}
	for _, other := range p.OtherCRS {
		if !sameCRS(other, ft.crs) || seen[other] {
			return fmt.Errorf("invalid WFS alternative CRS %q", other)
		}
		seen[other] = true
	}
	ft.otherCRS = slices.Clone(p.OtherCRS)
	ft.publicFields = make(map[string]string, len(ft.fields))
	aliases := 0
	for _, field := range ft.fields {
		if !validID(field.Name) || schemaType(field.Type) == "" {
			return fmt.Errorf("invalid field %q in collection %q", field.Name, ft.id)
		}
		if field.ExactNumberOutput && field.Type != cql2.Number {
			return fmt.Errorf("exact number output requires a Number field %q", field.Name)
		}
		if field.FilterType != "" && schemaType(field.FilterType) == "" {
			return fmt.Errorf("invalid filter type for field %q in collection %q", field.Name, ft.id)
		}
		name, alias := p.FieldNames[field.Name]
		if alias {
			aliases++
			if !publicName(name) || name == "geometry" {
				return fmt.Errorf("invalid WFS property name %q", name)
			}
		} else {
			name = XMLName(field.Name)
		}
		if _, ok := ft.byProperty[name]; ok {
			return fmt.Errorf("duplicate field %q in collection %q", name, ft.id)
		}
		ft.byProperty[name] = field
		ft.publicFields[field.Name] = name
	}
	if aliases != len(p.FieldNames) {
		return fmt.Errorf("unknown WFS field alias in %q", ft.id)
	}
	return nil
}

func (e *Engine) configurePublication(cfg Config) error {
	formats := cfg.OutputFormats
	if formats == nil {
		formats = []string{GML32, common.GeoJSON}
	}
	if len(formats) == 0 || len(formats) > 2 {
		return fmt.Errorf("invalid WFS output formats")
	}
	for _, format := range formats {
		if format != GML32 && format != common.GeoJSON || slices.Contains(e.formats, format) {
			return fmt.Errorf("invalid WFS output format %q", format)
		}
		e.formats = append(e.formats, format)
	}
	e.pageFilter, e.lowerPageKeys = cfg.PageFilter, cfg.LowercasePageKeys
	e.maxPageOffset = cfg.MaxPageOffset
	e.previousFromStartIndex = cfg.PreviousFromStartIndex
	e.pageEndpoint = e.endpoint
	if cfg.PageEndpoint != "" {
		u, err := url.Parse(cfg.PageEndpoint)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.ForceQuery || strings.Contains(cfg.PageEndpoint, "#") || strings.ContainsAny(cfg.PageEndpoint, " \t") || !xmlutil.ValidText(cfg.PageEndpoint) {
			return fmt.Errorf("invalid WFS page endpoint")
		}
		params, err := kvp.Parse(u.RawQuery, e.limits)
		if err != nil {
			return fmt.Errorf("invalid WFS page query: %w", err)
		}
		if u.RawQuery != "" {
			e.pageParameters = 1 + strings.Count(u.RawQuery, "&")
		}
		for name := range params.All() {
			if slices.Contains(e.stagePolicy.extensions, name) {
				return fmt.Errorf("WFS page endpoint cannot fix %s", name)
			}
			switch name {
			case "SERVICE", "VERSION", "REQUEST", "TYPENAME", "TYPENAMES", "NAMESPACES", "COUNT", "STARTINDEX", "RESULTTYPE", "OUTPUTFORMAT", "SRSNAME", "FILTER", "RESOURCEID", "BBOX", "ACCEPTVERSIONS", "ACCEPTFORMATS", "SECTIONS":
				return fmt.Errorf("WFS page endpoint cannot fix %s", name)
			}
		}
		e.pageEndpoint = u.String()
	}
	return nil
}
