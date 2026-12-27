package wcs_test

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestExceptionDeadlineCause(t *testing.T) {
	public := owscore.Fail(owscore.Internal, "", "internal")
	original := wcs.EncodeException(public, exception.Policy{})
	want := string(readPlan(t, original))
	if original.Status != 500 {
		t.Fatal(original.Status)
	}
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"cleanup", errors.Join(public, context.DeadlineExceeded), 500},
		{"timeout", context.DeadlineExceeded, 504},
		{"domain timeout", &owscore.Error{Kind: owscore.Internal, Message: "internal", Cause: context.DeadlineExceeded}, 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wcs.EncodeException(tc.err, exception.Policy{})
			body := string(readPlan(t, p))
			timeout := errors.Is(p.ProtocolError, context.DeadlineExceeded)
			t.Logf("status=%d timeout=%t xml=%s", p.Status, timeout, body)
			if p.Status != tc.status || !timeout || tc.status == 500 && (body != want || !errors.Is(p.ProtocolError, public)) {
				t.Fatal(p.Status, timeout, body)
			}
		})
	}
}

func TestCustomCoverageException(t *testing.T) {
	t.Parallel()
	failure := errors.New("private cloud trace")
	cfg := testConfig(func(context.Context, wcs.Window) (response.Payload, error) { return response.Payload{}, failure })
	cfg.ExceptionPolicy = exception.Policy{Version: "1.0.0", Customize: func(m owscore.Meta, k owscore.Kind, d exception.Details) exception.Details {
		if m.Protocol != owscore.WCS || k != owscore.Internal || strings.Contains(d.Message, "private") {
			t.Errorf("%+v %+v", m, d)
		}
		d.Status = 422
		d.Code = "Legacy<&"
		d.IncludeLocator = true
		d.Locator = ""
		d.Message = "Check <coverage> & retry"
		d.ContentType = "application/xml"
		return d
	}}
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var first string
	for _, p := range []*response.Plan{s.Handle(t.Context(), "GET", validQuery), wcs.EncodeException(failure, cfg.ExceptionPolicy)} {
		data := string(readPlan(t, p))
		if p.Status != 422 || p.Headers["Content-Type"] != "application/xml" || !strings.Contains(data, `version="1.0.0"`) || !strings.Contains(data, `code="Legacy&lt;&amp;" locator=""`) || !strings.Contains(data, "Check &lt;coverage&gt; &amp; retry") || strings.Contains(data, "private") || first != "" && first != data {
			t.Fatal(p.Status, data)
		}
		first = data
	}
	cfg.ExceptionPolicy.Version = "bad"
	if _, err := wcs.New(cfg); err == nil {
		t.Fatal("invalid report version")
	}
	cfg.ExceptionPolicy = exception.Policy{Customize: func(_ owscore.Meta, _ owscore.Kind, d exception.Details) exception.Details {
		d.ContentType = "text/xml\r\nprivate"
		return d
	}}
	checkException(t, wcs.EncodeException(failure, cfg.ExceptionPolicy), 500, "NoApplicableCode", "")
}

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
