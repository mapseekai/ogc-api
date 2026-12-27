package exception_test

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
	"github.com/mapseekai/ogc-api/wfs"
)

func TestPublicExceptionCause(t *testing.T) {
	public := owscore.Invalid("FORMAT")
	cleanup := errors.New("private cleanup failure")
	for name, encode := range map[string]func(error) (*response.Plan, error){
		"WMS": func(err error) (*response.Plan, error) {
			return exception.Encode(owscore.Meta{Protocol: owscore.WMS, Version: "1.3.0"}, err)
		},
		"WMTS": func(err error) (*response.Plan, error) {
			return exception.Encode(owscore.Meta{Protocol: owscore.WMTS, Version: "1.0.0"}, err)
		},
		"WFS": func(err error) (*response.Plan, error) { return wfs.EncodeException(err, exception.Policy{}) },
		"WCS": func(err error) (*response.Plan, error) { return wcs.EncodeException(err, exception.Policy{}), nil },
	} {
		t.Run(name, func(t *testing.T) {
			render := func(err error) (*response.Plan, string) {
				t.Helper()
				plan, err := encode(err)
				if err != nil {
					t.Fatal(err)
				}
				defer testutil.Finish(t, plan)
				body, err := io.ReadAll(plan.Body)
				if err != nil {
					t.Fatal(err)
				}
				return plan, string(body)
			}
			original, want := render(public)
			got, body := render(errors.Join(public, cleanup))
			var diagnostic *owscore.Error
			if got.Status != original.Status || body != want || !strings.Contains(body, public.Message) ||
				!errors.As(got.ProtocolError, &diagnostic) || diagnostic.Kind != public.Kind || !errors.Is(got.ProtocolError, public) ||
				!errors.Is(got.ProtocolError, cleanup) || strings.Contains(got.ProtocolError.Error(), cleanup.Error()) || public.Cause != nil {
				t.Fatalf("status=%d close=%v %s", got.Status, errors.Is(got.ProtocolError, cleanup), body)
			}
		})
	}
}

func TestWMTSExceptionLocators(t *testing.T) {
	for _, tc := range []struct {
		kind    owscore.Kind
		locator string
		status  int
		omit    bool
	}{
		{owscore.VersionMismatch, "ACCEPTVERSIONS", 400, true},
		{owscore.InvalidUpdateSequence, "UPDATESEQUENCE", 400, true},
		{owscore.Internal, "private", 500, true},
		{owscore.NotAcceptable, "Accept", 406, true},
		{owscore.PointOutOfRange, "J", 400, false},
		{owscore.UnsupportedOperation, "GetFeatureInfo", 501, false},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			plan, err := exception.Encode(owscore.Meta{Protocol: owscore.WMTS, Binding: owscore.KVP, Operation: owscore.GetCapabilities}, owscore.Fail(tc.kind, tc.locator, "Test"))
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, plan)
			data, err := io.ReadAll(plan.Body)
			if err != nil || plan.Status != tc.status || strings.Contains(string(data), "locator=") == tc.omit {
				t.Fatalf("%d: %s %v", plan.Status, data, err)
			}
		})
	}
}

func TestExceptionPolicy(t *testing.T) {
	type wire struct {
		version, code string
		locator       *string
		status        int
		media         string
	}
	format := func(value string) *string { return &value }
	message := "Expected <tile> & style"
	for _, tc := range []struct {
		name       string
		protocol   owscore.Protocol
		err        error
		original   wire
		compatible wire
	}{
		{"WMS invalid parameter", owscore.WMS, owscore.Fail(owscore.InvalidParameter, "A<&\"", message),
			wire{"1.3.0", "", format("A<&\""), 200, "text/xml"},
			wire{"1.3.0", "InvalidParameterValue", nil, 400, "application/xml; charset=utf-8"}},
		{"WMS internal", owscore.WMS, errors.New("private backend cause"),
			wire{"1.3.0", "", nil, 500, "text/xml"},
			wire{"1.3.0", "NoApplicableCode", nil, 500, "application/xml; charset=utf-8"}},
		{"WMTS version", owscore.WMTS, owscore.Fail(owscore.VersionMismatch, "ACCEPTVERSIONS", message),
			wire{"1.1.0", "VersionNegotiationFailed", nil, 400, "text/xml"},
			wire{"1.0.0", "VersionNegotiationFailed", format("ACCEPTVERSIONS"), 400, "application/xml; charset=utf-8"}},
		{"WMTS tile", owscore.WMTS, owscore.Fail(owscore.TileOutOfRange, "TILECOL", message),
			wire{"1.1.0", "TileOutOfRange", format("TILECOL"), 400, "text/xml"},
			wire{"1.0.0", "TileOutOfRange", format("tile<&\""), 404, "application/xml; charset=utf-8"}},
		{"WMTS empty locator", owscore.WMTS, owscore.Fail(owscore.InvalidParameter, "", message),
			wire{"1.1.0", "InvalidParameterValue", nil, 400, "text/xml"},
			wire{"1.0.0", "InvalidParameterValue", format(""), 400, "application/xml; charset=utf-8"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta := owscore.Meta{Protocol: tc.protocol, Binding: owscore.KVP, Version: "1.3.0"}
			if tc.protocol == owscore.WMTS {
				meta.Version = "1.0.0"
			}
			defaultPlan, err := exception.Encode(meta, tc.err)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, defaultPlan)
			policy := exception.Policy{
				Version: tc.compatible.version,
				Customize: func(meta owscore.Meta, kind owscore.Kind, details exception.Details) exception.Details {
					details.ContentType = "application/xml; charset=utf-8"
					if meta.Protocol == owscore.WMS {
						details.Code = string(kind)
						details.IncludeLocator = false
						if kind == owscore.InvalidParameter {
							details.Status = 400
						}
					} else {
						details.IncludeLocator = true
						if kind == owscore.TileOutOfRange {
							details.Status = 404
							details.Locator = "tile<&\""
						}
					}
					return details
				},
			}
			compatiblePlan, err := exception.EncodeWithPolicy(meta, tc.err, policy)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, compatiblePlan)
			for _, item := range []struct {
				plan *response.Plan
				want wire
			}{{defaultPlan, tc.original}, {compatiblePlan, tc.compatible}} {
				data, err := io.ReadAll(item.plan.Body)
				if err != nil || strings.Contains(string(data), "private backend cause") {
					t.Fatalf("unreadable or private error response: %s %v", data, err)
				}
				type body struct {
					WMSCode  string  `xml:"code,attr"`
					WMTSCode string  `xml:"exceptionCode,attr"`
					Locator  *string `xml:"locator,attr"`
					WMSText  string  `xml:",chardata"`
					WMTSText string  `xml:"ExceptionText"`
				}
				var report struct {
					XMLName xml.Name
					Version string `xml:"version,attr"`
					WMS     body   `xml:"ServiceException"`
					WMTS    body   `xml:"Exception"`
				}
				if err := xml.Unmarshal(data, &report); err != nil {
					t.Fatal(err)
				}
				code, locator, text := report.WMS.WMSCode, report.WMS.Locator, report.WMS.WMSText
				if tc.protocol == owscore.WMTS {
					code, locator, text = report.WMTS.WMTSCode, report.WMTS.Locator, report.WMTS.WMTSText
					if report.XMLName.Space != "http://www.opengis.net/ows/1.1" {
						t.Fatalf("WMTS exception namespace: %q", report.XMLName.Space)
					}
				}
				want := item.want
				if report.Version != want.version || code != want.code || (locator == nil) != (want.locator == nil) ||
					locator != nil && *locator != *want.locator || text != owscore.PublicError(tc.err).Message ||
					item.plan.Status != want.status || item.plan.Headers["Content-Type"] != want.media {
					t.Fatalf("HTTP %d %s body %s", item.plan.Status, item.plan.Headers["Content-Type"], data)
				}
			}
		})
	}
}

func TestExceptionPolicyRetainsEncodingLimit(t *testing.T) {
	meta := owscore.Meta{Protocol: owscore.WMTS}
	failure := owscore.Fail(owscore.InvalidParameter, "FORMAT", strings.Repeat("<", 64<<10))
	for _, policy := range []exception.Policy{{}, {Version: "1.0.0"}} {
		plan, err := exception.EncodeWithPolicy(meta, failure, policy)
		if plan != nil || err == nil {
			t.Fatalf("oversized exception produced a plan: %v", err)
		}
	}
}
