package wcs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestPreflight(t *testing.T) {
	for _, tc := range []struct {
		raw, locator string
		policy       wcs.ParsePolicy
	}{
		{getCapsQuery + "&SECTION=oops", "SECTION", wcs.ParsePolicy{}},
		{getCapsQuery + "&SECTION=/&section=x", "SECTION", wcs.ParsePolicy{}},
		{getCapsQuery + "&vendor=1&vendor=2", "VENDOR", wcs.ParsePolicy{Duplicates: wcs.RejectDuplicates}},
		{"SERVICE=WCS&REQUEST=GetCoverage&bad=1", "BAD", wcs.ParsePolicy{ParametersBeforeVersion: true, AllowedParameters: map[string][]string{"GetCoverage": {"SERVICE", "REQUEST"}}}},
		{"SERVICE=WCS&REQUEST=GetCoverage&bad=1", "VERSION", wcs.ParsePolicy{AllowedParameters: map[string][]string{"GetCoverage": {"SERVICE", "REQUEST"}}}},
		{describeQuery + "&COVERAGE=elevation,elevation", "COVERAGE", wcs.ParsePolicy{}},
		{validQuery + "&COVERAGE=", "COVERAGE", wcs.ParsePolicy{Duplicates: wcs.LastValue, EmptyAsMissing: []string{"coverage"}}},
		{validQuery + "&WIDTH=3", "WIDTH", wcs.ParsePolicy{}},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			_, raw := tc.policy.Parse(tc.raw, owscore.Limits{})
			_, decoded := tc.policy.ParseDecoded(decodedQuery(t, tc.raw), owscore.Limits{})
			cfg := testConfig(unexpectedRead(t))
			cfg.ParsePolicy = tc.policy
			s, err := wcs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			a, b := s.Handle(t.Context(), "GET", tc.raw), s.HandleDecoded(t.Context(), "GET", decodedQuery(t, tc.raw))
			readPlan(t, a)
			readPlan(t, b)
			for _, err := range []error{raw, decoded, a.ProtocolError, b.ProtocolError} {
				var e *owscore.Error
				if !errors.As(err, &e) || e.Locator != tc.locator || e.Kind != owscore.PublicError(raw).Kind {
					t.Fatalf("expected %s, got %#v", tc.locator, err)
				}
			}
		})
	}
}

func TestHandleParsed(t *testing.T) {
	policy := wcs.ParsePolicy{Duplicates: wcs.LastValue}
	fields := decodedQuery(t, validQuery+"&WIDTH=2")
	fields[3] = kvp.DecodedParameter{Name: "COVERAGE", Items: []string{"a,b"}}
	req, err := policy.ParseDecoded(fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	fields[3].Items[0] = "other"
	req.CoverageIDs()[0] = "wrong"
	if req.Operation() != "GetCoverage" || !slices.Equal(req.CoverageIDs(), []string{"a,b"}) {
		t.Fatal(req.CoverageIDs())
	}
	calls := 0
	cfg := testConfig(func(_ context.Context, w wcs.Window) (response.Payload, error) {
		calls++
		if w.CoverageID != "a,b" || w.Grid.Width != 2 {
			t.Fatal(w)
		}
		return response.Bytes("image/tiff", []byte("image")), nil
	})
	cfg.Coverages[0].ID = "a,b"
	cfg.ParsePolicy = policy
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if data := readPlan(t, s.HandleParsed(t.Context(), req)); string(data) != "image" {
			t.Fatal(string(data))
		}
	}
	for _, input := range []string{getCapsQuery + "&SECTION=/WCS_Capabilities/Service", describeQuery + "&COVERAGE=a%2Cb"} {
		r, err := policy.Parse(input, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if r.Operation() == "GetCapabilities" && r.Section() != "/WCS_Capabilities/Service" {
			t.Fatal(r.Section())
		}
		want := readPlan(t, s.Handle(t.Context(), "GET", input))
		if got := readPlan(t, s.HandleParsed(t.Context(), r)); !slices.Equal(got, want) {
			t.Fatal(string(got))
		}
	}
	for _, alter := range []func(*wcs.Config){
		func(c *wcs.Config) { c.ParsePolicy = wcs.ParsePolicy{} },
		func(c *wcs.Config) { c.Limits.MaxParameters = 9 },
		func(c *wcs.Config) { c.Limits.MaxImagePixels = 1 },
		func(c *wcs.Config) { c.Coverages = []wcs.Coverage{testConfig(unexpectedRead(t)).Coverages[0]} },
	} {
		other := cfg
		alter(&other)
		bound, err := wcs.New(other)
		if err != nil {
			t.Fatal(err)
		}
		plan := bound.HandleParsed(t.Context(), req)
		if data := readPlan(t, plan); plan.Status < 400 {
			t.Fatal(string(data))
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	readPlan(t, s.HandleParsed(ctx, req))
	readPlan(t, s.HandleParsed(t.Context(), wcs.ParsedRequest{}))
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestParameterReasons(t *testing.T) {
	cfg := testConfig(unexpectedRead(t))
	cfg.Coverages[0].NativeGrid.Bounds.MinX = 0
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		suffix, locator string
		reason          wcs.ParameterReason
	}{
		{"&BBOX=x", "BBOX", wcs.BBoxFormat},
		{"&BBOX=150,-42,181,-41", "BBOX", wcs.BBoxRange},
		{"&BBOX=151,-42,150,-41", "BBOX", wcs.BBoxRange},
		{"&BBOX=160,-42,161,-41", "BBOX", wcs.BBoxIntersection},
		{"&BBOX=150,-42,151,-41&WIDTH=1&RESY=1", "RESX", wcs.SizeConflict},
		{"&BBOX=150,-42,151,-41&WIDTH=no", "WIDTH", wcs.SizeFormat},
		{"&BBOX=150,-42,151,-41&RESX=0", "RESX", wcs.Resolution},
		{"&BBOX=150,-42,179,-41&RESX=16&RESY=1", "RESX", wcs.Resolution},
		{"&BBOX=0,-42,5e-324,-41&WIDTH=2&HEIGHT=1", "WIDTH", wcs.InvalidGrid},
		{"&BBOX=150,-42,151,-41&WIDTH=4&HEIGHT=4", "WIDTH", wcs.PixelLimit},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			raw := coverageQuery + tc.suffix
			for _, plan := range []*response.Plan{s.Handle(t.Context(), "GET", raw), s.HandleDecoded(t.Context(), "GET", decodedQuery(t, raw))} {
				data := readPlan(t, plan)
				e := owscore.PublicError(plan.ProtocolError)
				if plan.Status != 400 || e.Locator != tc.locator || !strings.Contains(string(data), `locator="`+tc.locator+`"`) {
					t.Fatal(string(data))
				}
				e.Message = "translated"
				if !errors.Is(plan.ProtocolError, tc.reason) {
					t.Fatalf("%v: %#v", tc.reason, e)
				}
			}
		})
	}
}

func TestServiceKeepsMetadataErrorOrder(t *testing.T) {
	s := newService(t, unexpectedRead(t))
	raw := describeQuery + "&COVERAGE=hidden,hidden"
	for _, plan := range []*response.Plan{s.Handle(t.Context(), "GET", raw), s.HandleDecoded(t.Context(), "GET", decodedQuery(t, raw))} {
		checkException(t, plan, 404, "CoverageNotDefined", "COVERAGE")
	}
}

func TestPreflightUsesRequestedBounds(t *testing.T) {
	s := newService(t, unexpectedRead(t))
	// Rounding expands the requested [149, 149.5] interval into the coverage.
	// The original extent still has to intersect it.
	req, err := (wcs.ParsePolicy{}).Parse(coverageQuery+"&BBOX=149,-42,149.5,-41&RESX=2&RESY=1", owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	plan := s.HandleParsed(t.Context(), req)
	if data := readPlan(t, plan); !errors.Is(plan.ProtocolError, wcs.BBoxIntersection) {
		t.Fatalf("%s", data)
	}
}

func ExampleParsePolicy_Parse() {
	policy := wcs.ParsePolicy{Duplicates: wcs.RejectDuplicates}
	query := "SERVICE=WCS&VERSION=1.0.0&REQUEST=DescribeCoverage&COVERAGE=a%2Cb,c"
	req, err := policy.Parse(query, owscore.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s %q\n", req.Operation(), req.CoverageIDs())
	// Output:
	// DescribeCoverage ["a,b" "c"]
}

func BenchmarkInvalidSection(b *testing.B) {
	const input = getCapsQuery + "&SECTION=invalid"
	b.Run("preflight", func(b *testing.B) {
		var policy wcs.ParsePolicy
		for b.Loop() {
			if _, err := policy.Parse(input, owscore.Limits{}); err == nil {
				b.Fatal("accepted invalid section")
			}
		}
	})
	b.Run("service", func(b *testing.B) {
		s := newService(b, unexpectedRead(b))
		for b.Loop() {
			plan := s.Handle(b.Context(), "GET", input)
			if plan.Status != 400 {
				b.Fatal(plan.Status)
			}
			readPlan(b, plan)
		}
	})
}
