package wcs

import (
	"context"
	"maps"
	"slices"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

// ParsedRequest is an immutable GET request for an authorized service to bind.
// Parsing requires no catalog or Reader. The zero value cannot be executed.
type ParsedRequest struct {
	operation, section string
	ids                []string
	policy             ParsePolicy
	params             kvp.Params
	bounds             Bounds // Original extent before resolution rounding.
	grid               Grid   // The preflight grid always has a positive height.
}

// Operation returns GetCapabilities, DescribeCoverage or GetCoverage.
func (req ParsedRequest) Operation() string { return req.operation }

// Section returns the requested GetCapabilities SECTION, or an empty string.
func (req ParsedRequest) Section() string { return req.section }

// CoverageIDs returns a copy of the explicit COVERAGE list in request order.
// A nil list in DescribeCoverage selects the service's entire authorized view.
func (req ParsedRequest) CoverageIDs() []string { return slices.Clone(req.ids) }

// Parse validates a raw GET query before the host loads coverage metadata.
// The service checks availability, native CRS, formats and intersection later.
func (p ParsePolicy) Parse(rawQuery string, limits owscore.Limits) (ParsedRequest, error) {
	params, err := kvp.Parse(rawQuery, limits)
	if err != nil {
		return ParsedRequest{}, err
	}
	return p.preflight(params, limits)
}

// ParseDecoded accepts one field per occurrence in wire order. Use Items for
// COVERAGE names containing commas. Bound wire bytes before decoding.
func (p ParsePolicy) ParseDecoded(fields []kvp.DecodedParameter, limits owscore.Limits) (ParsedRequest, error) {
	params, err := kvp.FromDecoded(fields, limits)
	if err != nil {
		return ParsedRequest{}, err
	}
	return p.preflight(params, limits)
}

// HandleParsed executes a request under the same parse policy. The service
// applies its own limits and catalog. The caller must finish each returned plan.
func (s *Service) HandleParsed(ctx context.Context, r ParsedRequest) *response.Plan {
	if err := ctx.Err(); err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	if r.operation == "" || !r.policy.equal(s.config.ParsePolicy) {
		return EncodeException(owscore.Invalid("REQUEST"), s.config.ExceptionPolicy)
	}
	if err := r.params.CheckLimits(s.config.Limits); err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	if len(r.ids) > s.config.Limits.MaxLayers {
		return EncodeException(owscore.Fail(owscore.TooLarge, "COVERAGE", "Too many list items"), s.config.ExceptionPolicy)
	}
	return s.execute(ctx, r)
}

func (p ParsePolicy) equal(other ParsePolicy) bool {
	return p.Duplicates == other.Duplicates &&
		p.RequireUppercase == other.RequireUppercase &&
		p.ParametersBeforeVersion == other.ParametersBeforeVersion &&
		slices.Equal(p.EmptyAsMissing, other.EmptyAsMissing) &&
		maps.EqualFunc(p.AllowedParameters, other.AllowedParameters, slices.Equal[[]string])
}

func (p ParsePolicy) preflight(params kvp.Params, limits owscore.Limits) (ParsedRequest, error) {
	policy, err := p.prepare()
	if err != nil {
		return ParsedRequest{}, err
	}
	limits = limits.Defaults()
	req, err := policy.parse(params, limits, nil)
	if err != nil {
		return ParsedRequest{}, err
	}
	if req.operation == getCoverage {
		if _, err := req.window(limits, nil); err != nil {
			return ParsedRequest{}, err
		}
	}
	return req, nil
}

func (p ParsePolicy) parse(params kvp.Params, limits owscore.Limits, available map[string]int) (ParsedRequest, error) {
	params, err := p.apply(params)
	if err != nil {
		return ParsedRequest{}, err
	}
	op, err := p.parseOperation(params)
	if err != nil {
		return ParsedRequest{}, err
	}
	req := ParsedRequest{operation: op, params: params, policy: p}
	switch op {
	case getCapabilities:
		r := kvp.Reader{Params: params}
		req.section = r.String("SECTION", false, true)
		r.String("UPDATESEQUENCE", false, true)
		if r.Err != nil {
			return ParsedRequest{}, r.Err
		}
		switch req.section {
		case "", "/", "/WCS_Capabilities", "/WCS_Capabilities/Service", "/WCS_Capabilities/Capability", "/WCS_Capabilities/ContentMetadata":
		default:
			return ParsedRequest{}, owscore.Invalid("SECTION")
		}
	case describeCoverage:
		ids, present, err := params.ListLimit("COVERAGE", limits.MaxLayers)
		if err != nil {
			return ParsedRequest{}, err
		}
		if present && len(ids) == 0 {
			return ParsedRequest{}, owscore.Invalid("COVERAGE")
		}
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if id == "" || seen[id] {
				return ParsedRequest{}, owscore.Invalid("COVERAGE")
			}
			// Preserve wire-order error precedence for a service with a catalog.
			// Preflight has no catalog and only validates the list itself.
			if _, ok := available[id]; available != nil && !ok {
				return ParsedRequest{}, coverageUnavailable()
			}
			seen[id] = true
		}
		req.ids = ids
	case getCoverage:
		ids, present, err := params.ListLimit("COVERAGE", 1)
		if err != nil || (present && (len(ids) != 1 || ids[0] == "")) {
			return ParsedRequest{}, owscore.Invalid("COVERAGE")
		}
		if !present {
			return ParsedRequest{}, owscore.Missing("COVERAGE")
		}
		req.ids = ids
	}
	return req, nil
}
