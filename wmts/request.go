// Package wmts implements WMTS 1.0.0 KVP and REST requests.
package wmts

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

const (
	VersionSectionsFormat CapabilitiesErrorOrder = iota
	VersionFormatSections
	FormatVersionSections
)

// CapabilitiesRequest records WMTS negotiation, selected sections and revision parameters.
// It retains raw query fields; it does not contain a generated document.
type CapabilitiesRequest struct {
	owscore.Meta
	AcceptVersions, Sections, AcceptFormats []string
	UpdateSequence                          string
	Parameters                              kvp.Params
}

// TileRequest selects a tile by string matrix identifiers and unsigned row/column indices.
// Catalog validation fills Dimensions; the parser alone cannot validate matrix bounds.
type TileRequest struct {
	// Conditions is supplied by the engine, never parsed from protocol query parameters.
	Conditions response.Conditions
	owscore.Meta
	Layer, Style, Format      string
	TileMatrixSet, TileMatrix string
	TileRow, TileCol          uint64
	Parameters                kvp.Params
	Dimensions                map[string]string
}

// FeatureInfoRequest adds pixel column/row and result format to a tile selection.
// FORMAT identifies the queried tile; INFOFORMAT describes the returned query data.
type FeatureInfoRequest struct {
	TileRequest
	PixelColumn, PixelRow uint64
	InfoFormat            string
}

// Request carries metadata and exactly one operation payload after successful parsing.
// On error, use only metadata for diagnostics and discard any partial payload.
type Request struct {
	owscore.Meta
	Capabilities *CapabilitiesRequest
	Tile         *TileRequest
	FeatureInfo  *FeatureInfoRequest
}

// ParsePolicy controls optional WMTS KVP compatibility. Keyword folding affects
// SERVICE, REQUEST and capabilities media types. List normalization affects
// GetCapabilities only; layer, style and matrix identifiers keep their spelling.
type ParsePolicy struct {
	AcceptApplicationXML bool
	FoldKeywords         bool
	TrimListItems        bool
	// IgnoreEmptyAcceptLists treats one empty ACCEPTFORMATS or ACCEPTVERSIONS value as absent.
	IgnoreEmptyAcceptLists   bool
	SplitDecodedCommas       bool
	StrictSections           bool
	CheckCapabilitiesVersion bool
	CapabilitiesErrorOrder   CapabilitiesErrorOrder
}

// CapabilitiesErrorOrder specifies which error wins when multiple capabilities
// negotiation fields fail. Service and operation errors always come first.
type CapabilitiesErrorOrder uint8

// Parse copies and validates a raw WMTS KVP query without consulting a catalog.
// Zero limit fields use defaults; the returned metadata remains available on error.
func Parse(raw string, limits owscore.Limits) (*Request, error) {
	return ParseWithPolicy(raw, limits, ParsePolicy{})
}

// ParseWithPolicy checks wire budgets before applying compatibility rules.
func ParseWithPolicy(raw string, limits owscore.Limits, policy ParsePolicy) (*Request, error) {
	p, err := kvp.Parse(raw, limits)
	if err != nil {
		return &Request{Meta: owscore.Meta{Protocol: owscore.WMTS, Binding: owscore.KVP, Version: "1.0.0"}}, err
	}
	return ParseParamsWithPolicy(p, owscore.KVP, policy)
}

// ParseParams interprets fields whose raw input limits were already enforced by kvp.Parse.
// REST callers must merge their trusted route fields first. Binding records error-response semantics.
func ParseParams(p kvp.Params, binding owscore.Binding) (*Request, error) {
	return ParseParamsWithPolicy(p, binding, ParsePolicy{})
}

// ParseParamsWithPolicy interprets the bounded parameters from kvp.Parse,
// kvp.FromValues or kvp.FromDecoded. The caller must bound any earlier decoding.
func ParseParamsWithPolicy(p kvp.Params, binding owscore.Binding, policy ParsePolicy) (*Request, error) {
	req := &Request{Meta: owscore.Meta{Protocol: owscore.WMTS, Binding: binding, Version: "1.0.0"}}
	if err := policy.Validate(); err != nil {
		return req, err
	}
	r := kvp.Reader{Params: p}
	service := r.String("SERVICE", true, false)
	if service != "WMTS" && !(policy.FoldKeywords && kvp.Key(service) == "WMTS") {
		r.SetError(owscore.Invalid("SERVICE"))
	}
	request := r.String("REQUEST", true, false)
	if policy.FoldKeywords {
		switch kvp.Key(request) {
		case "GETCAPABILITIES":
			request = string(owscore.GetCapabilities)
		case "GETTILE":
			request = string(owscore.GetTile)
		case "GETFEATUREINFO":
			request = string(owscore.GetFeatureInfo)
		}
	}
	req.Operation = owscore.Operation(request)
	if req.Operation != owscore.GetCapabilities {
		req.RequestedVersion = r.String("VERSION", true, false)
		if req.RequestedVersion != "" && req.RequestedVersion != "1.0.0" {
			r.SetError(owscore.Fail(owscore.VersionMismatch, "VERSION", "Unsupported WMTS version"))
		}
	}
	if req.Operation == owscore.GetCapabilities {
		req.Capabilities = parseCapabilities(req.Meta, &r, policy)
		req.Meta = req.Capabilities.Meta
		return req, r.Err
	}
	if req.Operation != owscore.GetTile && req.Operation != owscore.GetFeatureInfo {
		r.SetError(owscore.Invalid("REQUEST"))
		return req, r.Err
	}
	tile := TileRequest{Meta: req.Meta, Parameters: p}
	tile.Layer = r.String("LAYER", true, false)
	tile.Style = r.String("STYLE", true, false)
	tile.Format = r.String("FORMAT", binding == owscore.KVP || req.Operation == owscore.GetTile, false)
	tile.TileMatrixSet = r.String("TILEMATRIXSET", true, false)
	tile.TileMatrix = r.String("TILEMATRIX", true, false)
	tile.TileRow = r.Uint("TILEROW", true, 0)
	tile.TileCol = r.Uint("TILECOL", true, 0)
	if req.Operation == owscore.GetTile {
		req.Tile = &tile
		return req, r.Err
	}
	info := &FeatureInfoRequest{TileRequest: tile}
	info.PixelColumn = r.Uint("I", true, 0)
	info.PixelRow = r.Uint("J", true, 0)
	info.InfoFormat = r.String("INFOFORMAT", true, false)
	req.FeatureInfo = info
	return req, r.Err
}

// Validate rejects an unknown capabilities error order.
func (p ParsePolicy) Validate() error {
	switch p.CapabilitiesErrorOrder {
	case VersionSectionsFormat, VersionFormatSections, FormatVersionSections:
		return nil
	default:
		return fmt.Errorf("unknown WMTS capabilities error order %d", p.CapabilitiesErrorOrder)
	}
}

// CapabilitiesMediaType returns the first supported format, with text/xml as
// the default when no format was requested. An unsupported list returns "".
func (p ParsePolicy) CapabilitiesMediaType(formats []string) string {
	if formats == nil {
		return "text/xml"
	}
	for _, format := range formats {
		if format == "text/xml" || p.FoldKeywords && kvp.Key(format) == "TEXT/XML" {
			return "text/xml"
		}
		if p.AcceptApplicationXML && (format == "application/xml" || p.FoldKeywords && kvp.Key(format) == "APPLICATION/XML") {
			return "application/xml"
		}
	}
	return ""
}

func parseCapabilities(meta owscore.Meta, r *kvp.Reader, policy ParsePolicy) *CapabilitiesRequest {
	p := r.Params
	c := &CapabilitiesRequest{Meta: meta, Parameters: p}
	readList := func(name string) ([]string, bool, error) {
		list := p.List
		if policy.SplitDecodedCommas {
			list = p.DecodedList
		}
		values, present, err := list(name)
		if policy.TrimListItems {
			for i, value := range values {
				values[i] = strings.TrimSpace(value)
			}
		}
		if policy.IgnoreEmptyAcceptLists && err == nil && name != "SECTIONS" && len(values) == 1 && values[0] == "" {
			return nil, false, nil
		}
		return values, present, err
	}

	versions, hasVersions, versionErr := readList("ACCEPTVERSIONS")
	c.AcceptVersions = versions
	if versionErr == nil && hasVersions && !slices.Contains(versions, "1.0.0") {
		versionErr = owscore.Fail(owscore.VersionMismatch, "ACCEPTVERSIONS", "No supported version was requested")
	}
	if policy.CheckCapabilitiesVersion {
		version, _, err := p.One("VERSION")
		c.RequestedVersion = version
		if err != nil {
			versionErr = err
		} else if !hasVersions && version != "" && version != "1.0.0" {
			versionErr = owscore.Fail(owscore.VersionMismatch, "VERSION", "Unsupported WMTS version")
		}
	}

	sections, _, sectionErr := readList("SECTIONS")
	c.Sections = sections
	for i, section := range sections {
		switch section {
		case "ServiceIdentification", "ServiceProvider", "OperationsMetadata", "Contents", "Themes", "All":
			continue
		case "all", "":
			if !policy.StrictSections {
				if section == "all" {
					c.Sections[i] = "All"
				}
				continue
			}
		}
		sectionErr = owscore.Invalid("SECTIONS")
		break
	}
	formats, hasFormats, formatErr := readList("ACCEPTFORMATS")
	c.AcceptFormats = formats
	if formatErr == nil && hasFormats && policy.CapabilitiesMediaType(formats) == "" {
		formatErr = owscore.Invalid("ACCEPTFORMATS")
	}
	switch policy.CapabilitiesErrorOrder {
	case VersionFormatSections:
		r.SetError(versionErr)
		r.SetError(formatErr)
		r.SetError(sectionErr)
	case FormatVersionSections:
		r.SetError(formatErr)
		r.SetError(versionErr)
		r.SetError(sectionErr)
	default:
		r.SetError(versionErr)
		r.SetError(sectionErr)
		r.SetError(formatErr)
	}
	c.UpdateSequence = r.String("UPDATESEQUENCE", false, true)
	return c
}
