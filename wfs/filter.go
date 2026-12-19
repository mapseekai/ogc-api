package wfs

import (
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

func (e *Engine) compileFilter(wire wireRequest, ft *featureType) ([]string, *cql2.Expression, error) {
	root := wire.filter
	if root.name != (xml.Name{Space: fesNS, Local: "Filter"}) || len(root.children) == 0 || !root.allows(true) {
		return nil, nil, owscore.Invalid("FILTER")
	}
	idName := xml.Name{Space: fesNS, Local: "ResourceId"}
	if root.children[0].name == idName {
		wireIDs := make([]string, 0, len(root.children))
		for _, child := range root.children {
			if child.name != idName || len(child.children) != 0 || !child.allows(false, "rid") {
				return nil, nil, owscore.Invalid("FILTER")
			}
			wireIDs = append(wireIDs, child.attribute("rid"))
		}
		_, ids, err := e.resourceIDs(ft, wireIDs, "FILTER")
		return ids, nil, err
	}
	if len(root.children) != 1 {
		return nil, nil, owscore.Invalid("FILTER")
	}
	filter, err := e.expression(root.children[0], wire.namespaces, ft)
	if err != nil {
		return nil, nil, err
	}
	return nil, &filter, nil
}

func (e *Engine) expression(node *xmlNode, namespaces map[string]string, ft *featureType) (cql2.Expression, error) {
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
		return e.comparison(node, namespaces, ft)
	}
	if !node.allows(false) || (operator == cql2.Not && len(node.children) != 1) || (operator != cql2.Not && len(node.children) < 2) {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	expr := cql2.Expression{Kind: cql2.Operation, Operator: operator, Args: make([]cql2.Expression, 0, len(node.children))}
	for _, child := range node.children {
		argument, err := e.expression(child, namespaces, ft)
		if err != nil {
			return cql2.Expression{}, err
		}
		expr.Args = append(expr.Args, argument)
	}
	return expr, nil
}

func (e *Engine) comparison(node *xmlNode, namespaces map[string]string, ft *featureType) (cql2.Expression, error) {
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
	name := e.resolveQName(qualifiedValue{text: property.text.String(), node: property}, namespaces, false)
	field, exists := ft.byProperty[name]
	if !exists {
		return cql2.Expression{}, owscore.Invalid("FILTER")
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
	value, ok := scalarLiteral(field.Type, literal.text.String())
	if !ok {
		return cql2.Expression{}, owscore.Invalid("FILTER")
	}
	args := []cql2.Expression{operand, {Kind: cql2.LiteralKind, Literal: &value}}
	if propertyIndex == 1 {
		args[0], args[1] = args[1], args[0]
	}
	return cql2.Expression{Kind: cql2.Operation, Operator: operator, Args: args}, nil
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
