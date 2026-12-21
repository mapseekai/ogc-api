package wfs

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/owscore"
)

const (
	nameEscape = "p_"
	wfsSchema  = "https://schemas.opengis.net/wfs/2.0/wfs.xsd"
	gmlSchema  = "https://schemas.opengis.net/gml/3.2.1/gml.xsd"
)

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// XMLName preserves ordinary ASCII XML names. Reserved and other names map to
// p_ followed by the lowercase hexadecimal UTF-8 bytes of the original name.
// Names starting with p_ also use this encoding, so the mapping is injective.
func XMLName(name string) string {
	if namePattern.MatchString(name) && !strings.HasPrefix(name, nameEscape) && !strings.HasPrefix(strings.ToLower(name), "xml") {
		switch name {
		case "geometry", "gml_id", "fid", "id", "boundedBy", "name", "description", "descriptionReference", "identifier", "metaDataProperty", "location":
		default:
			return name
		}
	}
	return nameEscape + hex.EncodeToString([]byte(name))
}

// OriginalName reverses XMLName for valid UTF-8 names and rejects wire names
// that are outside that mapping's image.
func OriginalName(name string) (string, error) {
	original := name
	if encoded, ok := strings.CutPrefix(name, nameEscape); ok {
		decoded, err := hex.DecodeString(encoded)
		if err != nil || !utf8.Valid(decoded) {
			return "", fmt.Errorf("invalid WFS XML name encoding")
		}
		original = string(decoded)
	}
	if XMLName(original) != name {
		return "", fmt.Errorf("noncanonical WFS XML name")
	}
	return original, nil
}

func (e *Engine) encodeCapabilities(service owscore.Service) ([]byte, error) {
	if service.Title == "" {
		service.Title = "Web Feature Service"
	}
	for _, text := range []string{service.Title, service.Abstract, service.Fees, service.AccessConstraints} {
		if !xmlutil.ValidText(text) {
			return nil, fmt.Errorf("invalid service metadata")
		}
	}
	w := xmlutil.New(e.limits.MaxCapabilitiesBytes)
	w.Start("wfs:WFS_Capabilities", xmlutil.A("version", Version), xmlutil.A("xmlns:wfs", wfsNS), xmlutil.A("xmlns:ows", owsNS),
		xmlutil.A("xmlns:fes", fesNS), xmlutil.A("xmlns:xlink", xlinkNS), xmlutil.A("xmlns:xsi", xsiNS),
		xmlutil.A("xmlns:"+e.prefix, e.namespace), xmlutil.A("xsi:schemaLocation", wfsNS+" "+wfsSchema))
	w.Start("ows:ServiceIdentification")
	w.Element("ows:Title", service.Title)
	w.Optional("ows:Abstract", service.Abstract)
	if len(service.Keywords) != 0 {
		w.Start("ows:Keywords")
		for _, keyword := range service.Keywords {
			if !xmlutil.ValidText(keyword) {
				return nil, fmt.Errorf("invalid service keyword")
			}
			w.Element("ows:Keyword", keyword)
		}
		w.End()
	}
	w.Element("ows:ServiceType", "WFS")
	w.Element("ows:ServiceTypeVersion", Version)
	w.Optional("ows:Fees", service.Fees)
	w.Optional("ows:AccessConstraints", service.AccessConstraints)
	w.End()
	w.Start("ows:OperationsMetadata")
	for _, operation := range []string{getCapabilities, describeFeatureType, getFeature} {
		w.Start("ows:Operation", xmlutil.A("name", operation))
		w.Start("ows:DCP")
		w.Start("ows:HTTP")
		w.Element("ows:Get", "", xmlutil.A("xlink:href", e.endpoint))
		w.Element("ows:Post", "", xmlutil.A("xlink:href", e.endpoint))
		w.End()
		w.End()
		if operation == getFeature {
			w.Start("ows:Parameter", xmlutil.A("name", "outputFormat"))
			w.Start("ows:AllowedValues")
			for _, format := range e.formats {
				w.Element("ows:Value", format)
			}
			w.End()
			w.End()
		}
		w.End()
	}
	constraint(w, "ows", "KVPEncoding", "TRUE")
	constraint(w, "ows", "XMLEncoding", "TRUE")
	constraint(w, "ows", "CountDefault", strconv.FormatUint(e.defaultCount, 10))
	constraint(w, "ows", "ImplementsResultPaging", "TRUE")
	constraint(w, "ows", "PagingIsTransactionSafe", "FALSE")
	w.End()
	w.Start("wfs:FeatureTypeList")
	for _, ft := range e.types {
		w.Start("wfs:FeatureType")
		w.Element("wfs:Name", e.prefix+":"+ft.name)
		w.Element("wfs:Title", ft.title)
		w.Optional("wfs:Abstract", ft.abstract)
		w.Element("wfs:DefaultCRS", ft.label)
		for _, other := range ft.otherCRS {
			w.Element("wfs:OtherCRS", other)
		}
		w.Start("wfs:OutputFormats")
		for _, format := range e.formats {
			w.Element("wfs:Format", format)
		}
		w.End()
		if len(ft.bounds) != 0 {
			w.Start("ows:WGS84BoundingBox")
			w.Element("ows:LowerCorner", numberText(ft.bounds[0])+" "+numberText(ft.bounds[1]))
			w.Element("ows:UpperCorner", numberText(ft.bounds[2])+" "+numberText(ft.bounds[3]))
			w.End()
		}
		w.End()
	}
	w.End()
	w.Start("fes:Filter_Capabilities")
	w.Start("fes:Conformance")
	constraint(w, "fes", "ImplementsResourceId", "TRUE")
	w.End()
	w.Start("fes:Id_Capabilities")
	w.Element("fes:ResourceIdentifier", "", xmlutil.A("name", "fes:ResourceId"))
	w.End()
	w.Start("fes:Scalar_Capabilities")
	w.Element("fes:LogicalOperators", "")
	w.Start("fes:ComparisonOperators")
	for _, comparison := range comparisonOperators {
		w.Element("fes:ComparisonOperator", "", xmlutil.A("name", comparison.name))
	}
	w.End()
	w.End()
	w.End()
	w.End()
	return w.Bytes()
}

func (e *Engine) encodeSchema(types []*featureType) ([]byte, error) {
	w := xmlutil.New(e.limits.MaxCapabilitiesBytes)
	w.Start("xsd:schema", xmlutil.A("xmlns:xsd", xsdNS), xmlutil.A("xmlns:gml", gmlNS), xmlutil.A("xmlns:"+e.prefix, e.namespace),
		xmlutil.A("targetNamespace", e.namespace), xmlutil.A("elementFormDefault", "qualified"))
	w.Element("xsd:import", "", xmlutil.A("namespace", gmlNS), xmlutil.A("schemaLocation", gmlSchema))
	for _, ft := range types {
		typeName := ft.name + "Type"
		w.Element("xsd:element", "", xmlutil.A("name", ft.name), xmlutil.A("type", e.prefix+":"+typeName), xmlutil.A("substitutionGroup", "gml:AbstractFeature"))
		w.Start("xsd:complexType", xmlutil.A("name", typeName))
		w.Start("xsd:complexContent")
		w.Start("xsd:extension", xmlutil.A("base", "gml:AbstractFeatureType"))
		w.Start("xsd:sequence")
		w.Element("xsd:element", "", xmlutil.A("name", "geometry"), xmlutil.A("type", "gml:GeometryPropertyType"),
			xmlutil.A("minOccurs", "0"), xmlutil.A("nillable", "true"))
		for _, field := range ft.fields {
			name := ft.publicFields[field.Name]
			w.Start("xsd:element", xmlutil.A("name", name), xmlutil.A("type", schemaType(field.Type)), xmlutil.A("minOccurs", "0"), xmlutil.A("nillable", "true"))
			if name != field.Name && name == XMLName(field.Name) && xmlutil.ValidText(field.Name) {
				w.Start("xsd:annotation")
				w.Element("xsd:documentation", field.Name)
				w.End()
			}
			w.End()
		}
		w.End()
		w.End()
		w.End()
		w.End()
	}
	w.End()
	return w.Bytes()
}

func constraint(w *xmlutil.Writer, prefix, name, value string) {
	w.Start(prefix+":Constraint", xmlutil.A("name", name))
	w.Element("ows:NoValues", "")
	w.Element("ows:DefaultValue", value)
	w.End()
}

func schemaType(typ cql2.Type) string {
	switch typ {
	case cql2.String:
		return "xsd:string"
	case cql2.Integer:
		return "xsd:long"
	case cql2.Number:
		return "xsd:double"
	case cql2.Boolean:
		return "xsd:boolean"
	case cql2.Date:
		return "xsd:date"
	case cql2.Timestamp:
		return "xsd:dateTime"
	default:
		return ""
	}
}

func featureID(ft *featureType, id string) string {
	name := ft.encodedIDCollection
	if name == "" {
		name = ft.name
	}
	return "f_" + name + "." + base64.RawURLEncoding.EncodeToString([]byte(id))
}

func (e *Engine) parseFeatureID(wireID string) (*featureType, string) {
	if prefix, id, ok := strings.Cut(wireID, "."); ok && !strings.HasPrefix(wireID, "f_") {
		if ft := e.byIDPrefix[prefix]; ft != nil && validID(id) && ncName.MatchString(wireID) {
			return ft, id
		}
	}
	split := strings.LastIndexByte(wireID, '.')
	if split <= 2 || !strings.HasPrefix(wireID, "f_") || len(wireID)-split > base64.RawURLEncoding.EncodedLen(1024)+1 {
		return nil, ""
	}
	ft := e.byName[wireID[2:split]]
	if ft == nil {
		ft = e.byIDPrefix[wireID[:split]]
	}
	if ft == nil {
		return nil, ""
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(wireID[split+1:])
	if err != nil || !validID(string(raw)) || featureID(ft, string(raw)) != wireID {
		return nil, ""
	}
	return ft, string(raw)
}

func validID(value string) bool { return value != "" && len(value) <= 1024 && utf8.ValidString(value) }

func validPrefix(prefix string) bool {
	if !namePattern.MatchString(prefix) || strings.HasPrefix(strings.ToLower(prefix), "xml") {
		return false
	}
	switch prefix {
	case "wfs", "ows", "fes", "gml", "xsd", "xsi", "xlink":
		return false
	}
	return true
}

func validNamespace(raw string) bool {
	uri, err := url.Parse(raw)
	return err == nil && uri.IsAbs() && uri.User == nil && xmlutil.ValidText(raw) && !strings.ContainsAny(raw, " \t\r\n")
}

func numberText(value float64) string { return strconv.FormatFloat(value, 'g', -1, 64) }
