package wfs

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

// StagedRequest holds untrusted routing hints. The host selects an authorized
// catalog before calling Validate. It is immutable and safe to reuse. Its zero
// value cannot be validated.
type StagedRequest struct {
	route         ParsedRequest
	limits        owscore.Limits
	invalidFilter bool
	crossingBBox  bool
}

// FilterExtension holds a host-defined GetFeature filter. Name is uppercase,
// Value is decoded once. The zero value means there is no single extension.
type FilterExtension struct{ Name, Value string }

// StageOptions configures pre-authorization request parsing. The zero value
// applies the same rules as Stage without filter extensions.
type StageOptions struct {
	// FilterExtensions lists alternative GET filter names as in Config.
	FilterExtensions []string
	// MultilineFilterExtensions is the subset that may contain CR and LF.
	// Enable the same names on the target engine to accept those requests.
	MultilineFilterExtensions []string
	// WhitespaceFilterExtensions permits nonempty whitespace-only values in a
	// subset of FilterExtensions. CR and LF still require MultilineFilterExtensions.
	// Enable the same names on the target engine.
	WhitespaceFilterExtensions []string
	// DeferQueryCount exposes type names from multiple XML GetFeature Query
	// elements for authorization. Validate still rejects such requests.
	// A missing Query fails at Stage because there is no routing hint.
	DeferQueryCount bool
	// AllowCrossingBBox lets Validate accept CRS84 windows crossing the
	// antimeridian. Enable Config.AllowCrossingBBox on the receiving engine too.
	AllowCrossingBBox bool
}

// Stage reads a bounded GET query or POST body once. It checks the envelope,
// operation and parameter names. Selector errors are reported by Validate or
// Engine.HandleParsed. Body remains owned by the caller. filterExtensions
// declares alternative scalar GET filter names, matched case-insensitively.
// Each name must also be enabled on the target Config.FilterExtensions.
func Stage(ctx context.Context, input Input, limits owscore.Limits, filterExtensions ...string) (StagedRequest, error) {
	return StageOptions{FilterExtensions: filterExtensions}.Stage(ctx, input, limits)
}

// StageDecoded is Stage for ordered decoded GET parameters. Supply Value for
// extension filters. Bound wire bytes before decoding. Limits here include
// decoded names, values and separators, including extension parameters.
func StageDecoded(ctx context.Context, fields []kvp.DecodedParameter, limits owscore.Limits, filterExtensions ...string) (StagedRequest, error) {
	return StageOptions{FilterExtensions: filterExtensions}.StageDecoded(ctx, fields, limits)
}

// Stage reads a bounded request once, applying the configured extensions
// and XML query-count policy. The caller retains ownership of input.Body.
func (o StageOptions) Stage(ctx context.Context, input Input, limits owscore.Limits) (StagedRequest, error) {
	policy, err := o.policy()
	if err != nil {
		return StagedRequest{}, err
	}
	return stage(ctx, input, limits, policy)
}

// StageDecoded applies the configured extensions to ordered, decoded GET
// parameters. Bound wire bytes before decoding, as with StageDecoded.
func (o StageOptions) StageDecoded(ctx context.Context, fields []kvp.DecodedParameter, limits owscore.Limits) (StagedRequest, error) {
	policy, err := o.policy()
	if err != nil {
		return StagedRequest{}, err
	}
	params, err := readDecoded(ctx, fields, limits, policy.multiline)
	if err != nil {
		return StagedRequest{}, err
	}
	wire, err := readKVP(params, policy)
	if err != nil {
		return StagedRequest{}, err
	}
	return stageRoute(ctx, wire, params, limits, policy.crossingBBox)
}

// Operation returns the requested WFS operation.
func (s StagedRequest) Operation() string { return s.route.Operation() }

// TypeNames returns an independent copy of the unbound type names.
func (s StagedRequest) TypeNames() []TypeName { return s.route.TypeNames() }

// Namespaces returns an independent copy of the namespace bindings. For
// multiple XML queries these are the bindings in scope at the first query.
// Use TypeNames to resolve the declarations local to each query.
func (s StagedRequest) Namespaces() map[string]string { return s.route.Namespaces() }

// ResourceIDs returns unvalidated RESOURCEID or FES ResourceId hints.
// Multiple queries yield no hints, as can malformed selectors. Always
// authorize the bound catalog.
func (s StagedRequest) ResourceIDs() []string {
	if raw := s.route.wire.values["RESOURCEID"]; raw != "" {
		return resourceIDList(raw)
	}
	return s.route.ResourceIDs()
}

// FilterExtension returns the untrusted host filter before selector validation.
// Multiple distinct extensions yield the zero value and fail Validate.
func (s StagedRequest) FilterExtension() FilterExtension { return s.route.wire.extension }

// Validate checks selectors after host authorization without reading input
// again. Pass the result to Engine.HandleParsed to bind the authorized catalog.
// The host must check the semantics of any extension filter.
func (s StagedRequest) Validate(ctx context.Context) (ParsedRequest, error) {
	if err := ctx.Err(); err != nil {
		return ParsedRequest{}, err
	}
	if s.Operation() == "" {
		return ParsedRequest{}, owscore.Missing("REQUEST")
	}
	if s.route.wire.multipleQueries {
		return ParsedRequest{}, owscore.Invalid("QUERY")
	}
	if s.invalidFilter {
		return ParsedRequest{}, owscore.Invalid("FILTER")
	}
	return s.route.wire.finish(ctx, s.limits, s.route.params, s.crossingBBox)
}

type stagePolicy struct {
	extensions      []string
	multiline       []string
	whitespace      []string
	deferQueryCount bool
	crossingBBox    bool
}

func stage(ctx context.Context, input Input, limits owscore.Limits, policy stagePolicy) (StagedRequest, error) {
	wire, params, err := readInput(ctx, input, limits, policy)
	if err != nil {
		return StagedRequest{}, err
	}
	return stageRoute(ctx, wire, params, limits, policy.crossingBBox)
}

func stageRoute(ctx context.Context, wire wireRequest, params kvp.Params, limits owscore.Limits, crossingBBox bool) (StagedRequest, error) {
	// Read GET FILTER once for ResourceId hints, deferring errors until the
	// host can choose the appropriate response for the requested catalog.
	invalidFilter := !wire.readFilter()
	if err := ctx.Err(); err != nil {
		return StagedRequest{}, err
	}
	return StagedRequest{route: ParsedRequest{wire: wire, params: params}, limits: limits, invalidFilter: invalidFilter, crossingBBox: crossingBBox}, nil
}

func (o StageOptions) policy() (stagePolicy, error) {
	policy := stagePolicy{
		extensions: slices.Clone(o.FilterExtensions), multiline: []string{"FILTER"},
		deferQueryCount: o.DeferQueryCount, crossingBBox: o.AllowCrossingBBox,
	}
	for i, name := range policy.extensions {
		key := kvp.Key(name)
		if !namePattern.MatchString(name) || slices.Contains(policy.extensions[:i], key) ||
			slices.Contains(allowedParameters(getFeature), key) || slices.Contains(allowedParameters(getCapabilities), key) {
			return stagePolicy{}, fmt.Errorf("invalid WFS filter extension %q", name)
		}
		policy.extensions[i] = key
	}
	for _, name := range o.MultilineFilterExtensions {
		key := kvp.Key(name)
		if !slices.Contains(policy.extensions, key) || slices.Contains(policy.multiline, key) {
			return stagePolicy{}, fmt.Errorf("invalid multiline WFS filter extension %q", name)
		}
		policy.multiline = append(policy.multiline, key)
	}
	for _, name := range o.WhitespaceFilterExtensions {
		key := kvp.Key(name)
		if !slices.Contains(policy.extensions, key) || slices.Contains(policy.whitespace, key) {
			return stagePolicy{}, fmt.Errorf("invalid whitespace WFS filter extension %q", name)
		}
		policy.whitespace = append(policy.whitespace, key)
	}
	return policy, nil
}

func (p stagePolicy) allows(ext FilterExtension) bool {
	key := kvp.Key(ext.Name)
	return ext.Value != "" && slices.Contains(p.extensions, key) &&
		(strings.TrimSpace(ext.Value) != "" || slices.Contains(p.whitespace, key)) &&
		(!strings.ContainsAny(ext.Value, "\r\n") || slices.Contains(p.multiline, key))
}

func resourceIDList(raw string) []string {
	ids := strings.Split(raw, ",")
	for i, id := range ids {
		ids[i] = strings.TrimSpace(id)
	}
	return ids
}
