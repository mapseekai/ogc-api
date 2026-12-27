package wcs_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestParsedPolicyCase(t *testing.T) {
	const query = "SERVICE=WCS&REQUEST=GetCapabilities"
	cfg := testConfig(unexpectedRead(t))
	cfg.ParsePolicy.EmptyAsMissing = []string{"WiDth"}
	service, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"WiDth", "WIDTH", "width", "HEIGHT"} {
		t.Run(name, func(t *testing.T) {
			policy := wcs.ParsePolicy{EmptyAsMissing: []string{name}}
			check := func(req wcs.ParsedRequest, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				p := service.HandleParsed(t.Context(), req)
				data := readPlan(t, p)
				if (name == "HEIGHT" && p.Status != 400) || (name != "HEIGHT" && p.Status != 200) {
					t.Errorf("status %d: %.120s", p.Status, data)
				}
			}
			check(policy.Parse(query, owscore.Limits{}))
			check(policy.ParseDecoded(decodedQuery(t, query), owscore.Limits{}))
			if cfg.ParsePolicy.EmptyAsMissing[0] != "WiDth" || policy.EmptyAsMissing[0] != name {
				t.Fatal("caller-owned policy changed")
			}
		})
	}
}

func TestDecodedParity(t *testing.T) {
	for _, tc := range []struct {
		query         string
		status, reads int
	}{
		{"SERVICE=WCS&REQUEST=GetCapabilities&SECTION=/WCS_Capabilities/Service", 200, 0},
		{"SERVICE=WCS&REQUEST=DescribeCoverage&VERSION=1.0.0&COVERAGE=elevation", 200, 0},
		{validQuery, 200, 2}, {strings.ReplaceAll(validQuery, ",", "%2C") + "&INTERPOLATION=nearest+neighbor", 200, 2},
		{validQuery + "&INTERPOLATION=nearest%2Bneighbor", 400, 0},
		{validQuery + "&RESX=2", 400, 0}, {validQuery + "&Width=2", 400, 0},
		{"SERVICE=WCS&REQUEST=GetCapabilities&SECTION=invalid", 400, 0},
		{strings.Replace(validQuery, "1.0.0", "2.0.0", 1), 400, 0},
		{strings.Replace(validQuery, "WIDTH=1", "WIDTH=", 1), 400, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			var windows []wcs.Window
			s := newService(t, func(_ context.Context, w wcs.Window) (response.Payload, error) {
				windows = append(windows, w)
				return response.Bytes("image/tiff", []byte("tile")), nil
			})
			p := s.Handle(t.Context(), "GET", tc.query)
			q := s.HandleDecoded(t.Context(), "GET", decodedQuery(t, tc.query))
			a, b := readPlan(t, p), readPlan(t, q)
			if p.Status != tc.status || q.Status != p.Status || !slices.Equal(a, b) || len(windows) != tc.reads || len(windows) == 2 && windows[0] != windows[1] {
				t.Fatal(p.Status, q.Status, string(a), string(b), windows)
			}
		})
	}
}

func TestParsePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, query, code, locator string
		policy                     wcs.ParsePolicy
	}{
		{"case", strings.Replace(validQuery, "WIDTH", "width", 1), "InvalidParameterValue", "WIDTH", wcs.ParsePolicy{RequireUppercase: true}},
		{"empty", strings.Replace(validQuery, "WIDTH=1", "WIDTH=", 1), "MissingParameterValue", "WIDTH", wcs.ParsePolicy{EmptyAsMissing: []string{"width"}}},
		{"duplicates", validQuery + "&tag=x&TAG=y", "InvalidParameterValue", "TAG", wcs.ParsePolicy{Duplicates: wcs.RejectDuplicates}},
		{"order", "SERVICE=WCS&REQUEST=GetCoverage&bad=1", "InvalidParameterValue", "BAD", wcs.ParsePolicy{AllowedParameters: map[string][]string{"GetCoverage": {"SERVICE", "REQUEST"}}, ParametersBeforeVersion: true}},
		{"version", "SERVICE=WCS&REQUEST=GetCoverage&bad=1", "MissingParameterValue", "VERSION", wcs.ParsePolicy{AllowedParameters: map[string][]string{"GetCoverage": {"SERVICE", "REQUEST"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(unexpectedRead(t))
			cfg.ParsePolicy = tc.policy
			s, err := wcs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			clear(tc.policy.AllowedParameters)
			clear(tc.policy.EmptyAsMissing)
			checkException(t, s.Handle(t.Context(), "GET", tc.query), 400, tc.code, tc.locator)
			checkException(t, s.HandleDecoded(t.Context(), "GET", decodedQuery(t, tc.query)), 400, tc.code, tc.locator)
		})
	}
}

func TestDecodedCoverageID(t *testing.T) {
	cfg := testConfig(func(_ context.Context, w wcs.Window) (response.Payload, error) {
		if w.CoverageID != "a,b+" || w.Grid.Width != 2 {
			t.Fatal(w)
		}
		return response.Bytes("image/tiff", []byte("tile")), nil
	})
	cfg.Coverages[0].ID = "a,b+"
	cfg.ParsePolicy.Duplicates = wcs.LastValue
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(validQuery, "elevation", "a%2Cb%2B", 1) + "&width=2"
	fields := decodedQuery(t, raw)
	fields[3] = kvp.DecodedParameter{Name: "COVERAGE", Items: []string{"a,b+"}}
	for _, p := range []*response.Plan{s.Handle(t.Context(), "GET", raw), s.HandleDecoded(t.Context(), "GET", fields)} {
		if data := readPlan(t, p); p.Status != 200 || string(data) != "tile" {
			t.Fatal(string(data))
		}
	}
	fields[3].Items = []string{}
	checkException(t, s.HandleDecoded(t.Context(), "GET", fields), 400, "InvalidParameterValue", "COVERAGE")
}

func TestPolicyBudgets(t *testing.T) {
	cfg := testConfig(unexpectedRead(t))
	cfg.ParsePolicy.Duplicates = wcs.LastValue
	cfg.Limits.MaxParameters = 9
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []string{validQuery + "&Width=2", strings.Replace(validQuery, "elevation", strings.Repeat("x", 1<<20), 1)} {
		checkException(t, s.Handle(t.Context(), "GET", tc), 414, "InvalidParameterValue", "QUERY")
		checkException(t, s.HandleDecoded(t.Context(), "GET", decodedQuery(t, tc)), 414, "InvalidParameterValue", "QUERY")
	}
	for _, policy := range []wcs.ParsePolicy{{Duplicates: 99}, {AllowedParameters: map[string][]string{"Other": nil}}, {EmptyAsMissing: []string{""}}} {
		cfg.ParsePolicy = policy
		if _, err := wcs.New(cfg); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
}

func decodedQuery(t *testing.T, raw string) []kvp.DecodedParameter {
	t.Helper()
	var fields []kvp.DecodedParameter
	for part := range strings.SplitSeq(raw, "&") {
		k, v, _ := strings.Cut(part, "=")
		v, err := url.QueryUnescape(v)
		if err != nil {
			t.Fatal(err)
		}
		fields = append(fields, kvp.DecodedParameter{Name: k, Value: v})
	}
	return fields
}
