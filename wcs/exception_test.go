package wcs_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestServiceExceptionDocument(t *testing.T) {
	s := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
		return response.Payload{}, owscore.Fail(wcs.CoverageNotDefined, "SLOT <id>", "Missing <provider> & data")
	})
	plan := s.Handle(t.Context(), http.MethodGet, validQuery)
	body := checkException(t, plan, 404, "CoverageNotDefined", "SLOT <id>")
	if !strings.Contains(body, "Missing &lt;provider&gt; &amp; data") {
		t.Fatalf("error message is not escaped: %q", body)
	}
}

func TestRejectedMethodReturnsException(t *testing.T) {
	s := newService(t, unexpectedRead(t))
	plan := s.Handle(t.Context(), http.MethodPost, validQuery)
	checkException(t, plan, 405, "OperationNotSupported", "REQUEST")
	if plan.Headers["Allow"] != "GET" {
		t.Fatalf("Allow = %q, want GET", plan.Headers["Allow"])
	}
}

func TestOversizedExceptionIsBounded(t *testing.T) {
	s := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
		return response.Payload{}, owscore.Fail(owscore.Internal, "", strings.Repeat("<tag>", 64<<10))
	})
	plan := s.Handle(t.Context(), http.MethodGet, validQuery)
	body := checkException(t, plan, 500, "NoApplicableCode", "")
	if len(body) > 64<<10 || strings.Contains(body, "tag") {
		t.Fatalf("wanted bounded fallback, got %d bytes", len(body))
	}
}

func checkException(t testing.TB, plan *response.Plan, status int, code, locator string) string {
	t.Helper()
	data := readPlan(t, plan)
	if plan.Status != status || plan.Headers["Content-Type"] != "application/vnd.ogc.se_xml" || plan.Headers["Cache-Control"] != "no-store" || plan.ProtocolError == nil {
		t.Fatalf("error plan = %d %v %s, want status %d", plan.Status, plan.Headers, data, status)
	}
	var doc struct {
		XMLName xml.Name `xml:"http://www.opengis.net/ogc ServiceExceptionReport"`
		Version string   `xml:"version,attr"`
		Error   struct {
			Code    string `xml:"code,attr"`
			Locator string `xml:"locator,attr"`
		} `xml:"http://www.opengis.net/ogc ServiceException"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != "1.2.0" || doc.Error.Code != code || doc.Error.Locator != locator {
		t.Fatalf("exception = %+v, want 1.2.0 with %s at %q", doc, code, locator)
	}
	return string(data)
}
