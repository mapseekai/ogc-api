package wfs

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

const (
	maxXMLDepth = 32
	maxXMLNodes = 4096
)

type xmlNode struct {
	name       xml.Name
	parent     *xmlNode
	children   []*xmlNode
	attributes []xml.Attr
	bindings   map[string]string
	text       strings.Builder
	start      int
	end        int
}

func readPOST(ctx context.Context, input Input, limits owscore.Limits, deferQueryCount bool) (wireRequest, error) {
	if input.RawQuery != "" {
		return wireRequest{}, owscore.Fail(owscore.InvalidParameter, "QUERY", "POST operation parameters belong in the XML body")
	}
	if !xmlFormat(input.ContentType) {
		return wireRequest{}, owscore.Fail(owscore.InvalidParameter, "Content-Type", "Use an XML request body")
	}
	if input.Body == nil {
		return wireRequest{}, owscore.Missing("XML")
	}
	limit := min(int64(limits.MaxQueryBytes), math.MaxInt64-1)
	reader := &response.Reader{Context: ctx, Source: input.Body, Length: -1}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return wireRequest{}, fmt.Errorf("read WFS request body: %w", err)
	}
	if int64(len(data)) > limit {
		return wireRequest{}, owscore.Fail(owscore.TooLarge, "XML", "XML body exceeds the configured limit")
	}
	size := len(data)
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	root, err := parseXML(data)
	if err != nil || root.name.Space != wfsNS {
		return wireRequest{}, owscore.Invalid("XML")
	}
	values := map[string]string{"REQUEST": root.name.Local}
	allowed := []string{"service", "version", "handle"}
	switch root.name.Local {
	case getCapabilities:
	case describeFeatureType:
		allowed = append(allowed, "outputFormat")
	case getFeature:
		allowed = append(allowed, "outputFormat", "startIndex", "count", "resultType")
	default:
		return wireRequest{}, owscore.Fail(owscore.UnsupportedOperation, "REQUEST", "Operation is unavailable for this service")
	}
	if err := collectAttributes(root, values, true, allowed...); err != nil {
		return wireRequest{}, err
	}
	if err := checkBase(values); err != nil {
		return wireRequest{}, err
	}
	wire := wireRequest{values: values, bodyBytes: size}
	switch root.name.Local {
	case getCapabilities:
		for _, list := range root.children {
			key, item := "", ""
			switch list.name.Local {
			case "AcceptVersions":
				key, item = "ACCEPTVERSIONS", "Version"
			case "AcceptFormats":
				key, item = "ACCEPTFORMATS", "OutputFormat"
			case "Sections":
				key, item = "SECTIONS", "Section"
			}
			text, ok := capabilityValues(list, item)
			if !ok || values[key] != "" {
				return wireRequest{}, owscore.Invalid("XML")
			}
			values[key] = text
		}
	case describeFeatureType:
		for _, name := range root.children {
			if name.name.Space != wfsNS || name.name.Local != "TypeName" || !name.isTextOnly() {
				return wireRequest{}, owscore.Invalid("TYPENAMES")
			}
			wire.typeNames = append(wire.typeNames, qualifiedValue{text: name.text.String(), node: name})
		}
	case getFeature:
		wire.multipleQueries = len(root.children) > 1
		if len(root.children) == 0 || wire.multipleQueries && !deferQueryCount {
			return wireRequest{}, owscore.Invalid("QUERY")
		}
		for _, query := range root.children {
			if query.name.Space != wfsNS || query.name.Local != "Query" || len(query.children) > 1 || !query.allows(false, "typeNames", "srsName", "handle") {
				return wireRequest{}, owscore.Invalid("QUERY")
			}
			types := strings.Fields(query.attribute("typeNames"))
			if len(types) != 1 {
				return wireRequest{}, owscore.Invalid("TYPENAMES")
			}
			wire.typeNames = append(wire.typeNames, qualifiedValue{text: types[0], node: query})
			if err := collectAttributes(query, values, false, "typeNames", "srsName", "handle"); err != nil {
				return wireRequest{}, err
			}
			delete(values, "TYPENAMES")
			if !wire.multipleQueries && len(query.children) == 1 {
				wire.filter = query.children[0]
				wire.filterXML = wire.filter.standaloneXML(data)
			}
		}
	}
	return wire, nil
}

func parseXML(data []byte) (*xmlNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root, current *xmlNode
	count, depth := 0, 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives are unavailable")
		case xml.ProcInst:
			if start != 0 || value.Target != "xml" {
				return nil, fmt.Errorf("unexpected XML processing instruction")
			}
		case xml.StartElement:
			count, depth = count+1, depth+1
			if count > maxXMLNodes || depth > maxXMLDepth {
				return nil, fmt.Errorf("XML request complexity exceeds limit")
			}
			node := &xmlNode{name: value.Name, parent: current, start: start}
			seen := make(map[xml.Name]bool, len(value.Attr))
			for _, attr := range value.Attr {
				if seen[attr.Name] {
					return nil, fmt.Errorf("duplicate XML attribute")
				}
				seen[attr.Name] = true
				if attr.Name.Space == "xmlns" || attr.Name == (xml.Name{Local: "xmlns"}) {
					prefix := attr.Name.Local
					if attr.Name.Space == "" {
						prefix = ""
					}
					if node.bindings == nil {
						node.bindings = make(map[string]string)
					}
					node.bindings[prefix] = attr.Value
				} else {
					node.attributes = append(node.attributes, attr)
				}
			}
			if current != nil {
				current.children = append(current.children, node)
			} else if root == nil {
				root = node
			} else {
				return nil, fmt.Errorf("multiple XML roots")
			}
			current = node
		case xml.EndElement:
			current.end = int(decoder.InputOffset())
			current, depth = current.parent, depth-1
		case xml.CharData:
			if current != nil {
				current.text.Write(value)
			} else if len(bytes.TrimSpace(value)) != 0 {
				return nil, fmt.Errorf("text outside XML root")
			}
		}
	}
	if root == nil || current != nil {
		return nil, fmt.Errorf("incomplete XML document")
	}
	return root, nil
}

func (n *xmlNode) namespace(prefix string) (string, bool) {
	for ; n != nil; n = n.parent {
		if space, ok := n.bindings[prefix]; ok {
			return space, true
		}
	}
	return "", false
}

func (n *xmlNode) attribute(name string) string {
	for _, attr := range n.attributes {
		if attr.Name == (xml.Name{Local: name}) {
			return attr.Value
		}
	}
	return ""
}

func (n *xmlNode) allows(schemaHint bool, names ...string) bool {
	if strings.TrimSpace(n.text.String()) != "" {
		return false
	}
	for _, attr := range n.attributes {
		if schemaHint && attr.Name.Space == xsiNS && (attr.Name.Local == "schemaLocation" || attr.Name.Local == "noNamespaceSchemaLocation") {
			continue
		}
		if attr.Name.Space != "" || !slices.Contains(names, attr.Name.Local) {
			return false
		}
	}
	return true
}

func (n *xmlNode) isTextOnly() bool { return len(n.attributes) == 0 && len(n.children) == 0 }

// Carry inherited namespace declarations into the standalone GET FILTER XML.
func (n *xmlNode) standaloneXML(data []byte) string {
	inScope := make(map[string]string)
	for parent := n; parent != nil; parent = parent.parent {
		for prefix, uri := range parent.bindings {
			if _, exists := inScope[prefix]; !exists {
				inScope[prefix] = uri
			}
		}
	}
	prefixes := make([]string, 0, len(inScope))
	for prefix := range inScope {
		if _, local := n.bindings[prefix]; !local {
			prefixes = append(prefixes, prefix)
		}
	}
	slices.Sort(prefixes)
	raw := data[n.start:n.end]
	cut := 1 + bytes.IndexAny(raw[1:], " \t\r\n/>")
	var out strings.Builder
	out.Write(raw[:cut])
	for _, prefix := range prefixes {
		out.WriteString(" xmlns")
		if prefix != "" {
			out.WriteByte(':')
			out.WriteString(prefix)
		}
		out.WriteString(`="`)
		_ = xml.EscapeText(&out, []byte(inScope[prefix]))
		out.WriteByte('"')
	}
	out.Write(raw[cut:])
	return out.String()
}

func collectAttributes(node *xmlNode, values map[string]string, hints bool, names ...string) error {
	if !node.allows(hints, names...) {
		return owscore.Invalid("XML")
	}
	for _, attr := range node.attributes {
		if attr.Name.Space != "" || attr.Name.Local == "handle" {
			continue
		}
		if attr.Value == "" {
			return owscore.Invalid(strings.ToUpper(attr.Name.Local))
		}
		values[strings.ToUpper(attr.Name.Local)] = attr.Value
	}
	return nil
}

func capabilityValues(list *xmlNode, item string) (string, bool) {
	if item == "" || list.name.Space != owsNS || len(list.children) == 0 || !list.allows(false) {
		return "", false
	}
	values := make([]string, 0, len(list.children))
	for _, child := range list.children {
		text := strings.TrimSpace(child.text.String())
		if child.name != (xml.Name{Space: owsNS, Local: item}) || !child.isTextOnly() || text == "" || strings.ContainsRune(text, ',') {
			return "", false
		}
		values = append(values, text)
	}
	return strings.Join(values, ","), true
}
