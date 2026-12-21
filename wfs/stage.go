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
}

// FilterExtension holds a host-defined GetFeature filter. Name is uppercase,
// Value is decoded once. The zero value means there is no single extension.
type FilterExtension struct{ Name, Value string }

// Stage reads a bounded GET query or POST body once. It checks the envelope,
// operation and parameter names. Selector errors are reported by Validate or
// Engine.HandleParsed. Body remains owned by the caller. filterExtensions
// declares alternative scalar GET filter names, matched case-insensitively.
// Each name must also be enabled on the target Config.FilterExtensions.
func Stage(ctx context.Context, input Input, limits owscore.Limits, filterExtensions ...string) (StagedRequest, error) {
	names, err := filterExtensionNames(filterExtensions)
	if err != nil {
		return StagedRequest{}, err
	}
	return stage(ctx, input, limits, names)
}

// StageDecoded is Stage for ordered decoded GET parameters. Supply Value for
// extension filters. Bound wire bytes before decoding. Limits here include
// decoded names, values and separators, including extension parameters.
func StageDecoded(ctx context.Context, fields []kvp.DecodedParameter, limits owscore.Limits, filterExtensions ...string) (StagedRequest, error) {
	names, err := filterExtensionNames(filterExtensions)
	if err != nil {
		return StagedRequest{}, err
	}
	params, err := readDecoded(ctx, fields, limits)
	if err != nil {
		return StagedRequest{}, err
	}
	wire, err := readKVP(params, names)
	if err != nil {
		return StagedRequest{}, err
	}
	return stageRoute(ctx, wire, params, limits)
}

// Operation returns the requested WFS operation.
func (s StagedRequest) Operation() string { return s.route.Operation() }

// TypeNames returns an independent copy of the unbound type names.
func (s StagedRequest) TypeNames() []TypeName { return s.route.TypeNames() }

// Namespaces returns an independent copy of the namespace bindings.
func (s StagedRequest) Namespaces() map[string]string { return s.route.Namespaces() }

// ResourceIDs returns unvalidated RESOURCEID or FES ResourceId hints.
// Malformed selectors can yield no hints. Always authorize the bound catalog.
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
	if s.invalidFilter {
		return ParsedRequest{}, owscore.Invalid("FILTER")
	}
	return s.route.wire.finish(ctx, s.limits, s.route.params)
}

func stage(ctx context.Context, input Input, limits owscore.Limits, names []string) (StagedRequest, error) {
	wire, params, err := readInput(ctx, input, limits, names)
	if err != nil {
		return StagedRequest{}, err
	}
	return stageRoute(ctx, wire, params, limits)
}

func stageRoute(ctx context.Context, wire wireRequest, params kvp.Params, limits owscore.Limits) (StagedRequest, error) {
	// Read GET FILTER once for ResourceId hints, deferring errors until the
	// host can choose the appropriate response for the requested catalog.
	invalidFilter := !wire.readFilter()
	if err := ctx.Err(); err != nil {
		return StagedRequest{}, err
	}
	return StagedRequest{route: ParsedRequest{wire: wire, params: params}, limits: limits, invalidFilter: invalidFilter}, nil
}

func filterExtensionNames(names []string) ([]string, error) {
	out := slices.Clone(names)
	for i, name := range out {
		key := kvp.Key(name)
		if !namePattern.MatchString(name) || slices.Contains(out[:i], key) ||
			slices.Contains(allowedParameters(getFeature), key) || slices.Contains(allowedParameters(getCapabilities), key) {
			return nil, fmt.Errorf("invalid WFS filter extension %q", name)
		}
		out[i] = key
	}
	return out, nil
}

func resourceIDList(raw string) []string {
	ids := strings.Split(raw, ",")
	for i, id := range ids {
		ids[i] = strings.TrimSpace(id)
	}
	return ids
}
