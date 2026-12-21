package wfs

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/owscore"
)

// XMLFilterMapping resolves references in GET FILTER and POST XML. A nil
// callback uses WFS's built-in mapping for that kind of reference. A callback
// error rejects the filter. Callbacks must honor context cancellation and be
// safe to call concurrently.
type XMLFilterMapping struct {
	// ExactNumbers preserves Number comparisons as exact CQL2 decimals within
	// NumberLimits. The default uses float64.
	// Integer fields retain their signed 64-bit range.
	ExactNumbers bool
	// PreserveNumberSpelling implies ExactNumbers and retains the trimmed
	// spelling of Number literals for cql2.Options.PreserveNumberSpelling.
	PreserveNumberSpelling bool
	// LexicalNumbers forwards Number comparisons with the trimmed literal
	// spelling. It uses NumberLimits.MaxBytes without applying MaxExponent.
	// Encode with cql2.Options.LexicalNumbers to retain the spelling.
	LexicalNumbers bool
	// NumberLimits bounds each exact Number literal after trimming. Nonzero
	// settings require ExactNumbers, PreserveNumberSpelling or LexicalNumbers.
	// The WFS request size limit still applies. Use the same limits for CQL2 encoding.
	NumberLimits cql2.NumberLimits
	// ValueReference returns the original name of a field in the collection.
	ValueReference func(context.Context, XMLReference) (string, error)
	// ResourceID returns a feature ID and the original ID of its collection.
	ResourceID func(context.Context, XMLReference) (MappedResourceID, error)
}

// XMLReference identifies a FES reference in the selected collection.
type XMLReference struct {
	CollectionID string
	// Text is the XML-decoded text or attribute value before trimming.
	Text string
	// LocalName is the trimmed reference with its namespace prefix removed.
	LocalName string
	// NamespaceURI is the in-scope binding of the prefix. Unqualified references
	// have an empty URI.
	NamespaceURI string
}

// MappedResourceID identifies one feature using original Reader IDs.
type MappedResourceID struct {
	CollectionID string
	ID           string
}

var comparisonOperators = [...]struct {
	name string
	op   cql2.Operator
}{
	{"PropertyIsEqualTo", cql2.Equal},
	{"PropertyIsNotEqualTo", cql2.NotEqual},
	{"PropertyIsLessThan", cql2.Less},
	{"PropertyIsLessThanOrEqualTo", cql2.LessEqual},
	{"PropertyIsGreaterThan", cql2.Greater},
	{"PropertyIsGreaterThanOrEqualTo", cql2.GreaterEqual},
	{"PropertyIsNull", cql2.IsNull},
}

var doublePattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[Ee][+-]?[0-9]+)?$`)

func (e *Engine) compileFilter(ctx context.Context, wire wireRequest, ft *featureType) ([]string, *cql2.Expression, error) {
	// Parsing already checked the Filter envelope and ResourceId list.
	children := wire.filter.children
	if children[0].name.Local == "ResourceId" {
		ids, err := e.filterResourceIDs(ctx, ft, wire.namespaces, children)
		return ids, nil, err
	}
	filter, err := e.expression(ctx, children[0], wire.namespaces, ft)
	if err != nil {
		return nil, nil, err
	}
	return nil, &filter, nil
}

func (e *Engine) filterResourceIDs(ctx context.Context, ft *featureType, namespaces map[string]string, children []*xmlNode) ([]string, error) {
	ids := make([]string, 0, len(children))
	mapID := e.xmlFilter.ResourceID
	var seen map[string]bool
	if mapID != nil {
		seen = make(map[string]bool, len(children))
	}
	for _, child := range children {
		rid := child.attribute("rid")
		if mapID == nil {
			ids = append(ids, rid)
			continue
		}
		ref, ok := xmlReference(ft.id, qualifiedValue{text: rid, node: child}, namespaces)
		if !ok {
			return nil, owscore.Invalid("FILTER")
		}
		canonicalType, canonicalID := e.parseFeatureID(strings.TrimSpace(ref.Text))
		if canonicalType != nil && canonicalType != ft {
			return nil, owscore.Invalid("FILTER")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		mapped, err := mapID(ctx, ref)
		if err != nil || mapped.CollectionID != ft.id || !validID(mapped.ID) ||
			(canonicalType != nil && mapped.ID != canonicalID) {
			return nil, invalidMapping(err)
		}
		if !seen[mapped.ID] {
			seen[mapped.ID] = true
			ids = append(ids, mapped.ID)
		}
	}
	if mapID != nil {
		return ids, nil
	}
	_, ids, err := e.resourceIDs(ft, ids, "FILTER")
	return ids, err
}

func (e *Engine) expression(ctx context.Context, node *xmlNode, namespaces map[string]string, ft *featureType) (cql2.Expression, error) {
	if node.name.Space != fesNS {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	var operator cql2.Operator
	switch node.name.Local {
	case "And":
		operator = cql2.And
	case "Or":
		operator = cql2.Or
	case "Not":
		operator = cql2.Not
	default:
		return e.comparison(ctx, node, namespaces, ft)
	}
	if !node.allows(false) || (operator == cql2.Not && len(node.children) != 1) || (operator != cql2.Not && len(node.children) < 2) {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	expr := cql2.Expression{Kind: cql2.Operation, Operator: operator, Args: make([]cql2.Expression, 0, len(node.children))}
	for _, child := range node.children {
		argument, err := e.expression(ctx, child, namespaces, ft)
		if err != nil {
			return cql2.Expression{}, err
		}
		expr.Args = append(expr.Args, argument)
	}
	return expr, nil
}

func (e *Engine) comparison(ctx context.Context, node *xmlNode, namespaces map[string]string, ft *featureType) (cql2.Expression, error) {
	var operator cql2.Operator
	for _, comparison := range comparisonOperators {
		if comparison.name == node.name.Local {
			operator = comparison.op
			break
		}
	}
	propertyName := xml.Name{Space: fesNS, Local: "ValueReference"}
	literalName := xml.Name{Space: fesNS, Local: "Literal"}
	var property, literal *xmlNode
	var propertyIndex int
	for i, child := range node.children {
		if !child.isTextOnly() {
			return cql2.Expression{}, owscore.Invalid("FILTER")
		}
		switch {
		case child.name == propertyName && property == nil:
			property, propertyIndex = child, i
		case child.name == literalName && literal == nil:
			literal = child
		default:
			return cql2.Expression{}, owscore.Invalid("FILTER")
		}
	}
	if operator == "" || property == nil {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	field, err := e.filterField(ctx, ft, namespaces, qualifiedValue{text: property.text.String(), node: property})
	if err != nil {
		return cql2.Expression{}, err
	}
	operand := cql2.Expression{Kind: cql2.Property, Property: field.Name, PropertyType: field.Type}
	if operator == cql2.IsNull {
		if literal != nil || !node.allows(false) {
			return cql2.Expression{}, owscore.Invalid("FILTER")
		}
		return cql2.Expression{Kind: cql2.Operation, Operator: operator, Args: []cql2.Expression{operand}}, nil
	}
	if literal == nil || !node.allows(false, "matchCase", "matchAction") {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	for _, attribute := range node.attributes {
		switch attribute.Name.Local {
		case "matchCase":
			if attribute.Value != "true" && attribute.Value != "1" {
				return cql2.Expression{}, owscore.Invalid("FILTER")
			}
		case "matchAction":
			if attribute.Value != "Any" {
				return cql2.Expression{}, owscore.Invalid("FILTER")
			}
		}
	}
	if field.Type == cql2.Boolean && operator != cql2.Equal && operator != cql2.NotEqual {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	value, ok := e.xmlFilter.comparisonLiteral(field.Type, literal.text.String())
	if !ok {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	args := []cql2.Expression{operand, {Kind: cql2.LiteralKind, Literal: &value}}
	if propertyIndex == 1 {
		args[0], args[1] = args[1], args[0]
	}
	return cql2.Expression{Kind: cql2.Operation, Operator: operator, Args: args}, nil
}

func (e *Engine) filterField(ctx context.Context, ft *featureType, namespaces map[string]string, value qualifiedValue) (Field, error) {
	var name string
	if mapField := e.xmlFilter.ValueReference; mapField != nil {
		ref, ok := xmlReference(ft.id, value, namespaces)
		if !ok || !ncName.MatchString(ref.LocalName) {
			return Field{}, owscore.Invalid("FILTER")
		}
		if err := ctx.Err(); err != nil {
			return Field{}, err
		}
		original, err := mapField(ctx, ref)
		if err != nil || !validID(original) {
			return Field{}, invalidMapping(err)
		}
		name = ft.publicFields[original]
		if name != ref.LocalName && (ref.NamespaceURI == "" || ref.NamespaceURI == e.namespace) {
			if _, exists := ft.byProperty[ref.LocalName]; exists {
				return Field{}, owscore.Invalid("FILTER")
			}
		}
	} else {
		name = e.resolveQName(value, namespaces, false)
	}
	if field, exists := ft.byProperty[name]; exists {
		if field.FilterType != "" {
			field.Type = field.FilterType
		}
		return field, nil
	}
	return Field{}, owscore.Invalid("FILTER")
}

func xmlReference(collectionID string, value qualifiedValue, namespaces map[string]string) (XMLReference, bool) {
	ref := XMLReference{CollectionID: collectionID, Text: value.text, LocalName: strings.TrimSpace(value.text)}
	prefix, local, qualified := strings.Cut(ref.LocalName, ":")
	if !qualified {
		return ref, ref.LocalName != ""
	}
	if !namePattern.MatchString(prefix) || local == "" {
		return XMLReference{}, false
	}
	uri, bound := value.node.namespace(prefix)
	if !bound {
		uri = namespaces[prefix]
	}
	if !validNamespace(uri) {
		return XMLReference{}, false
	}
	ref.LocalName, ref.NamespaceURI = local, uri
	return ref, true
}

func invalidMapping(cause error) *owscore.Error {
	err := owscore.Invalid("FILTER")
	err.Cause = cause
	return err
}

func (m XMLFilterMapping) comparisonLiteral(typ cql2.Type, text string) (cql2.Literal, bool) {
	if typ == cql2.Number && m.LexicalNumbers {
		literal, err := m.NumberLimits.ParseNumberSpelling(strings.TrimSpace(text))
		return literal, err == nil
	}
	if typ == cql2.Number && (m.ExactNumbers || m.PreserveNumberSpelling) {
		raw := strings.TrimSpace(text)
		literal, err := m.NumberLimits.ParseNumberLiteral(raw)
		if err == nil && m.PreserveNumberSpelling {
			literal.NumberSpelling = strings.Clone(raw)
		}
		return literal, err == nil
	}
	return scalarLiteral(typ, text)
}

func scalarLiteral(typ cql2.Type, text string) (cql2.Literal, bool) {
	value := strings.TrimSpace(text)
	switch typ {
	case cql2.String:
		return cql2.Literal{Type: typ, Text: text}, xmlutil.ValidText(text)
	case cql2.Integer:
		number, err := strconv.ParseInt(value, 10, 64)
		return cql2.Literal{Type: cql2.Number, Number: json.Number(strconv.FormatInt(number, 10))}, err == nil
	case cql2.Number:
		number, err := strconv.ParseFloat(value, 64)
		return cql2.Literal{Type: typ, Number: json.Number(numberText(number))}, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) && doublePattern.MatchString(value)
	case cql2.Boolean:
		switch value {
		case "true", "1":
			return cql2.Literal{Type: typ, Boolean: true}, true
		case "false", "0":
			return cql2.Literal{Type: typ}, true
		}
	case cql2.Date:
		date, err := time.Parse(time.DateOnly, value)
		return cql2.Literal{Type: typ, Text: value}, err == nil && date.Year() > 0
	case cql2.Timestamp:
		instant, err := common.ParseDatetime(value)
		if err != nil || !instant.Instant {
			return cql2.Literal{}, false
		}
		stamp := instant.Start.UTC()
		return cql2.Literal{Type: typ, Text: stamp.Format(time.RFC3339Nano)}, stamp.Year() > 0 && stamp.Year() < 10000
	}
	return cql2.Literal{}, false
}
