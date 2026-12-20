package wms_test

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wms"
)

func TestParameterReason(t *testing.T) {
	for _, version := range wms.Versions() {
		base := mapQuery(version)
		for _, tc := range []struct {
			field, value string
			reason       wms.ParameterReason
		}{
			{"BBOX", "1,2", wms.BBoxCount}, {"BBOX", "secret,2,3,4", wms.BBoxNumber},
			{"BBOX", "NaN,2,3,4", wms.BBoxNonFinite}, {"BBOX", "1,2,1,4", wms.BBoxSpan},
			{"WIDTH", "18446744073709551616", wms.SizeRange},
			{"BBOX", "0x1p9999,2,3,4", wms.BBoxNumber},
			{"BBOX", "1e9999,2,3,4", wms.BBoxNonFinite},
			{"WIDTH", "secret", wms.SizeFormat}, {"HEIGHT", "0", wms.SizeRange},
			{"WIDTH", "256", wms.PixelLimit},
		} {
			t.Run(version+"/"+tc.value, func(t *testing.T) {
				t.Parallel()
				prefix, rest, _ := strings.Cut(base, tc.field+"=")
				_, suffix, _ := strings.Cut(rest, "&")
				raw := prefix + tc.field + "=" + tc.value + "&" + suffix
				opts := wms.Options{}
				if tc.reason == wms.PixelLimit {
					opts.Limits.MaxImagePixels = 1
				}
				if tc.field == "BBOX" {
					raw = strings.Replace(raw, "WIDTH=256", "WIDTH=bad", 1)
				}
				_, err := wms.Parse(raw, opts)
				var e *owscore.Error
				want := owscore.InvalidParameter
				if tc.reason == wms.PixelLimit {
					want = owscore.TooLarge
				}
				if !errors.As(err, &e) || !errors.Is(err, tc.reason) || e.Locator != tc.field || e.Kind != want || strings.Contains(err.Error(), "secret") {
					t.Fatalf("%s: %v %#v", tc.reason, err, e)
				}
			})
		}
	}
}

func TestOversizedListsStopBeforeFurtherMapWork(t *testing.T) {
	base := "SERVICE=WMS&VERSION=1.3.0&REQUEST=GetMap&LAYERS=a&STYLES=&CRS=CRS:84&BBOX=0,0,1,1&WIDTH=1&HEIGHT=1&FORMAT=image/png"
	for _, tc := range []struct{ field, original string }{{"LAYERS", "LAYERS=a"}, {"STYLES", "STYLES="}} {
		t.Run(tc.field, func(t *testing.T) {
			query := strings.Replace(base, tc.original, tc.field+"="+strings.Repeat("a,", 29999)+"a", 1)
			called := false
			req, err := wms.Parse(query, wms.Options{AxisResolver: func(string) wms.AxisOrder { called = true; return wms.XY }})
			var e *owscore.Error
			if !errors.As(err, &e) || e.Kind != owscore.TooLarge || e.Locator != tc.field {
				t.Fatalf("wrong limit error: %v", err)
			}
			if called || req.Map != nil {
				t.Fatal("continued map work after list limit failure")
			}
		})
	}
}

func TestAllVersionsNormalize(t *testing.T) {
	for _, v := range wms.Versions() {
		t.Run(v, func(t *testing.T) {
			r, e := wms.Parse(mapQuery(v), wms.Options{})
			if e != nil {
				t.Fatal(e)
			}
			if r.Map.Bounds != [4]float64{100, 20, 110, 30} || r.Map.Format != "image/png" || !r.Map.Normalized {
				t.Fatalf("%+v", r.Map)
			}
			if !reflect.DeepEqual(r.Map.Styles, []string{"", ""}) {
				t.Fatal(r.Map.Styles)
			}
		})
	}
}

func TestCapabilitiesNegotiation(t *testing.T) {
	for _, tt := range []struct{ v, w string }{{"", "1.3.0"}, {"0.9.0", "1.0.0"}, {"1.1.5", "1.1.1"}, {"9.0.0", "1.3.0"}} {
		t.Run(tt.v, func(t *testing.T) {
			q := "SERVICE=WMS&REQUEST=GetCapabilities"
			if tt.v != "" {
				q += "&VERSION=" + tt.v
			}
			r, e := wms.Parse(q, wms.Options{})
			if e != nil || r.Version != tt.w {
				t.Fatal(r, e)
			}

		})
	}
	if _, e := wms.Parse(strings.ReplaceAll(mapQuery("1.1.1"), "VERSION=1.1.1", "VERSION=1.2.0"), wms.Options{}); e == nil {
		t.Fatal("map was silently downgraded")
	}
}

func TestVersionPrecedenceAndLegacyAliases(t *testing.T) {
	for _, suffix := range []string{"VERSION=1.1.1&WMTVER=1.0.0", "WMTVER=9.9.9&VERSION=1.1.1"} {
		r, err := wms.Parse("SERVICE=WMS&REQUEST=GetCapabilities&"+suffix, wms.Options{})
		if err != nil || r.Version != "1.1.1" {
			t.Fatalf("VERSION must take precedence: %+v %v", r, err)
		}
	}
	q := strings.ReplaceAll(mapQuery("1.1.1"), "REQUEST=GetMap", "REQUEST=map")
	if r, err := wms.Parse(q, wms.Options{}); err != nil || r.Operation != owscore.GetMap {
		t.Fatalf("legacy map alias: %+v %v", r, err)
	}
	q = strings.ReplaceAll(mapQuery("1.3.0"), "REQUEST=GetMap", "REQUEST=GetFeatureInfo") + "&QUERY_LAYERS=unknown&I=0&J=0&INFO_FORMAT=application/json"
	_, err := wms.Parse(q, wms.Options{})
	var protocolError *owscore.Error
	if !errors.As(err, &protocolError) || protocolError.Kind != owscore.LayerNotDefined {
		t.Fatalf("unknown query layer: %v", err)
	}
}

func TestMapRejections(t *testing.T) {
	q := mapQuery("1.3.0")
	tests := []string{
		strings.ReplaceAll(q, "STYLES=,&", ""), q + "&layers=c",
		strings.ReplaceAll(q, "BBOX=20,100,30,110", "BBOX=NaN,0,1,2"),
		strings.ReplaceAll(q, "WIDTH=256", "WIDTH=18446744073709551616"),
		strings.ReplaceAll(q, "HEIGHT=128", "HEIGHT=0"),
		strings.ReplaceAll(q, "SERVICE=WMS", "SERVICE=WMTS"),
		strings.ReplaceAll(q, "REQUEST=GetMap", "REQUEST=getmap"),
	}
	for _, s := range tests {
		t.Run(s, func(t *testing.T) {
			if _, e := wms.Parse(s, wms.Options{}); e == nil {
				t.Errorf("accepted %s", s)
			}

		})
	}
}

func TestUnknownAxisAndInfo(t *testing.T) {
	r, e := wms.Parse(strings.ReplaceAll(mapQuery("1.3.0"), "EPSG:4326", "CUSTOM:1"), wms.Options{})
	if e != nil || r.Map.Normalized {
		t.Fatal(r, e)
	}
	q := strings.ReplaceAll(mapQuery("1.3.0"), "REQUEST=GetMap", "REQUEST=GetFeatureInfo") + "&QUERY_LAYERS=b&I=255&J=127&INFO_FORMAT=application/json&FEATURE_COUNT=invalid"
	r, e = wms.Parse(q, wms.Options{})
	if e != nil || r.FeatureInfo.FeatureCount != 1 {
		t.Fatal(r, e)
	}
	if _, e = wms.Parse(strings.ReplaceAll(q, "I=255", "I=256"), wms.Options{}); e == nil {
		t.Fatal("pixel boundary accepted")
	}
}

func TestParsedValuesWithWMSSingleVersionPolicy(t *testing.T) {
	opts := wms.Options{Versions: []string{"1.3.0"}}
	policy := wms.ParsePolicy{
		AllowedOperations: []owscore.Operation{owscore.GetCapabilities, owscore.GetMap},
		AllowedParameters: map[owscore.Operation][]string{
			owscore.GetMap: {"SERVICE", "VERSION", "REQUEST", "LAYERS", "STYLES", "CRS", "BBOX", "WIDTH", "HEIGHT", "FORMAT", "TRANSPARENT"},
		},
		Defaults:       map[string]string{"VERSION": "1.3.0", "FORMAT": "image/png", "TRANSPARENT": "TRUE"},
		EmptyAsMissing: []string{"SERVICE", "TRANSPARENT"}, RejectDuplicateParameters: true,
		RejectLegacyAliases: true, StrictCapabilitiesFormat: true,
	}
	input := url.Values{
		"service": {""}, "request": {"GetMap"}, "layers": {"roads,paths"}, "styles": {"day,"},
		"crs": {"EPSG:4326"}, "bbox": {"20,100,30,110"}, "width": {"256"}, "height": {"128"}, "transparent": {""},
	}
	params, err := kvp.FromValues(input, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wms.ParseParams(params, opts); err == nil || owscore.PublicError(err).Locator != "SERVICE" {
		t.Fatalf("default mode should reject empty service: %v", err)
	}
	r, err := wms.ParseParamsWithPolicy(params, opts, policy)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "1.3.0" || r.RequestedVersion != "" || r.Map.Format != "image/png" ||
		!r.Map.Transparent || !reflect.DeepEqual(r.Map.Styles, []string{"day", ""}) ||
		r.Map.Bounds != [4]float64{100, 20, 110, 30} || r.Map.Parameters.Has("VERSION") ||
		!r.Map.Parameters.Has("SERVICE") {
		t.Fatalf("effective map request %+v", r.Map)
	}
	base := strings.ReplaceAll(mapQuery("1.3.0"), "STYLES=,", "STYLES=day,")
	for _, tc := range []struct {
		name, raw, locator string
		kind               owscore.Kind
	}{
		{"missing capabilities service", "SERVICE=&REQUEST=GetCapabilities", "SERVICE", owscore.MissingParameter},
		{"format mismatch", "SERVICE=WMS&REQUEST=GetCapabilities&FORMAT=application/json", "FORMAT", owscore.InvalidFormat},
		{"legacy name", "REQUEST=capabilities", "REQUEST", owscore.InvalidParameter},
		{"duplicate unknown key", base + "&x-custom=1&X-CUSTOM=2", "X-CUSTOM", owscore.InvalidParameter},
		{"unsupported fields", base + "&X-CUSTOM=1&SLD_BODY=2", "SLD_BODY", owscore.InvalidParameter},
		{"wrong style count", strings.ReplaceAll(base, "STYLES=day,", "STYLES=day"), "STYLES", owscore.InvalidParameter},
		{"older version", strings.ReplaceAll(base, "VERSION=1.3.0", "VERSION=1.1.1"), "VERSION", owscore.VersionMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := wms.ParseWithPolicy(tc.raw, opts, policy)
			if err == nil || owscore.PublicError(err).Kind != tc.kind || owscore.PublicError(err).Locator != tc.locator {
				t.Fatalf("expected %s %s, got %v", tc.kind, tc.locator, err)
			}
		})
	}
	if _, err := wms.ParseParamsWithPolicy(params, wms.Options{Limits: owscore.Limits{MaxQueryBytes: 64}}, policy); err == nil ||
		owscore.PublicError(err).Kind != owscore.TooLarge {
		t.Fatalf("policy bypassed the consumer's input budget: %v", err)
	}
}

func TestDecodedEmptyLists(t *testing.T) {
	fields := []kvp.DecodedParameter{
		{Name: "SERVICE", Value: "WMS"}, {Name: "VERSION", Value: "1.3.0"}, {Name: "REQUEST", Value: "GetMap"},
		{Name: "LAYERS", Items: []string{}}, {Name: "STYLES"}, {Name: "CRS", Value: "CRS:84"},
		{Name: "BBOX", Value: "0,0,1,1"}, {Name: "WIDTH", Value: "1"}, {Name: "HEIGHT", Value: "1"}, {Name: "FORMAT", Value: "image/png"},
	}
	params, err := kvp.FromDecoded(fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = wms.ParseParamsWithPolicy(params, wms.Options{}, wms.ParsePolicy{})
	if err == nil || owscore.PublicError(err).Kind != owscore.InvalidParameter || owscore.PublicError(err).Locator != "LAYERS" {
		t.Fatalf("empty decoded list: %v", err)
	}
	fields[3].Items = []string{"roads"}
	fields[4].Items = []string{}
	params, err = kvp.FromDecoded(fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	req, err := wms.ParseParamsWithPolicy(params, wms.Options{}, wms.ParsePolicy{})
	if err != nil || len(req.Map.Styles) != 1 || req.Map.Styles[0] != "" {
		t.Fatalf("empty decoded styles: %v, %v", req, err)
	}
}

func TestWMSPolicyErrorOrder(t *testing.T) {
	const raw = "SERVICE=WMS&REQUEST=GetFeatureInfo&VERSION="
	policy := wms.ParsePolicy{AllowedOperations: []owscore.Operation{owscore.GetMap}}
	if _, err := wms.ParseWithPolicy(raw, wms.Options{}, policy); err == nil || owscore.PublicError(err).Locator != "VERSION" {
		t.Fatalf("the default order should reject the empty VERSION first: %v", err)
	}
	aliases := wms.ParsePolicy{OperationBeforeVersion: true, RejectLegacyAliases: true}
	if _, err := wms.ParseWithPolicy("SERVICE=WMS&REQUEST=capabilities&VERSION=bad", wms.Options{Versions: []string{"1.3.0"}}, aliases); err == nil || owscore.PublicError(err).Locator != "REQUEST" {
		t.Fatalf("legacy alias should fail before version: %v", err)
	}
	policy.OperationBeforeVersion = true
	if _, err := wms.ParseWithPolicy(raw, wms.Options{}, policy); err == nil || owscore.PublicError(err).Locator != "REQUEST" {
		t.Fatalf("the configured order should reject the unavailable operation first: %v", err)
	}
}

func BenchmarkLayerLimitAllocations(b *testing.B) {
	for _, count := range []int{1, 65, 30000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			layers := strings.TrimSuffix(strings.Repeat("a,", count), ",")
			query := "SERVICE=WMS&VERSION=1.3.0&REQUEST=GetMap&LAYERS=" + layers + "&STYLES=&CRS=CRS:84&BBOX=0,0,1,1&WIDTH=1&HEIGHT=1&FORMAT=image/png"
			b.ReportMetric(float64(len(query)), "query-bytes")
			b.ReportAllocs()
			for b.Loop() {
				_, err := wms.Parse(query, wms.Options{})
				if count > 64 && err == nil {
					b.Fatal("expected layer limit rejection")
				}
				if count <= 64 && err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add(mapQuery("1.3.0"))
	f.Add(strings.Replace(mapQuery("1.3.0"), "20,100,30,110", "1,2,Inf,4", 1))
	f.Add(mapQuery("1.0.0"))
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = wms.Parse(s, wms.Options{Limits: owscore.Limits{MaxQueryBytes: 4096}})
	})
}

func BenchmarkParse(b *testing.B) {
	query := mapQuery("1.3.0")
	for b.Loop() {
		if _, err := wms.Parse(query, wms.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func mapQuery(version string) string {
	p := "SERVICE=WMS&VERSION=" + version + "&REQUEST=GetMap&LAYERS=a,b&STYLES=,&SRS=EPSG:4326&BBOX=100,20,110,30&WIDTH=256&HEIGHT=128&FORMAT=image/png"
	if version == "1.3.0" {
		p = strings.ReplaceAll(p, "SRS=", "CRS=")
		p = strings.ReplaceAll(p, "BBOX=100,20,110,30", "BBOX=20,100,30,110")
	}
	if version == "1.0.0" {
		p = strings.ReplaceAll(p, "VERSION=", "WMTVER=")
		p = strings.ReplaceAll(p, "REQUEST=GetMap", "REQUEST=map")
		p = strings.ReplaceAll(p, "image/png", "PNG")
	}
	return p
}
