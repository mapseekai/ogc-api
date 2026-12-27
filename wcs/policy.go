package wcs

import (
	"fmt"
	"maps"
	"slices"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

const (
	// DefaultDuplicates rejects repeats of fields consumed by the operation.
	DefaultDuplicates DuplicatePolicy = iota
	// RejectDuplicates also rejects repeated extension fields.
	RejectDuplicates
	// LastValue selects the last occurrence before applying empty-value rules.
	LastValue
)

// DuplicatePolicy controls repeated KVP names, including case variants.
type DuplicatePolicy uint8

// ParsePolicy applies to both raw and decoded requests. The zero value retains
// WCS defaults. New copies the slices and map. AllowedParameters lists all
// permitted keys (including SERVICE and REQUEST) for each restricted operation.
// Use GetCapabilities, DescribeCoverage or GetCoverage as operation names.
// Field names in the configuration are ASCII case-insensitive.
type ParsePolicy struct {
	Duplicates        DuplicatePolicy
	RequireUppercase  bool
	EmptyAsMissing    []string
	AllowedParameters map[string][]string
	// ParametersBeforeVersion checks the operation allowlist before VERSION.
	ParametersBeforeVersion bool
}

func (p ParsePolicy) prepare() (ParsePolicy, error) {
	if p.Duplicates > LastValue {
		return p, fmt.Errorf("invalid WCS duplicate policy")
	}
	p.EmptyAsMissing = slices.Clone(p.EmptyAsMissing)
	p.AllowedParameters = maps.Clone(p.AllowedParameters)
	for op, keys := range p.AllowedParameters {
		switch op {
		case getCapabilities, describeCoverage, getCoverage:
		default:
			return p, fmt.Errorf("unknown WCS operation %q", op)
		}
		names := slices.Clone(keys)
		for i, k := range names {
			if k == "" {
				return p, fmt.Errorf("empty WCS parameter name")
			}
			names[i] = kvp.Key(k)
		}
		slices.Sort(names)
		p.AllowedParameters[op] = names
	}
	for i, name := range p.EmptyAsMissing {
		if name == "" {
			return p, fmt.Errorf("empty WCS parameter name")
		}
		p.EmptyAsMissing[i] = kvp.Key(name)
	}
	return p, nil
}

func (p ParsePolicy) apply(params kvp.Params) (kvp.Params, error) {
	if p.RequireUppercase {
		if err := params.CheckUppercase(); err != nil {
			return kvp.Params{}, err
		}
	}
	switch p.Duplicates {
	case LastValue:
		params = params.WithLastValues()
	case RejectDuplicates:
		if err := params.Unique(slices.Sorted(maps.Keys(params.All()))...); err != nil {
			return kvp.Params{}, err
		}
	}
	return params.WithDefaults(nil, p.EmptyAsMissing)
}

func (p ParsePolicy) checkAllowed(op string, params kvp.Params) error {
	allowed, ok := p.AllowedParameters[op]
	if !ok {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(params.All())) {
		if _, found := slices.BinarySearch(allowed, name); !found {
			return owscore.Invalid(name)
		}
	}
	return nil
}
