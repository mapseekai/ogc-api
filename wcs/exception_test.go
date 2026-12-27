package wcs_test

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestExceptionCustomDomainProjection(t *testing.T) {
	primary := missingCoverage{errors.New("private backend")}
	cleanup := owscore.Invalid("cleanup")
	body := &watchedBody{Reader: strings.NewReader("tiff"), closeErr: cleanup}
	svc := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
		return response.Stream("image/tiff", body, 4), primary
	})
	plan := svc.Handle(t.Context(), "GET", validQuery)
	joined := errors.Join(primary, cleanup)
	for _, tc := range []struct {
		name       string
		plan       *response.Plan
		hasCleanup bool
	}{
		{"service", plan, true},
		{"direct", wcs.EncodeException(primary, exception.Policy{}), false},
		{"wrapped", wcs.EncodeException(fmt.Errorf("wrapped: %w", primary), exception.Policy{}), false},
		{"joined", wcs.EncodeException(joined, exception.Policy{}), true},
		{"public", wcs.EncodeException(owscore.PublicError(joined), exception.Policy{}), true},
		{"repeat", wcs.EncodeException(plan.ProtocolError, exception.Policy{}), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkException(t, tc.plan, 404, "CoverageNotDefined", "COVERAGE")
			if !errors.Is(tc.plan.ProtocolError, primary) || errors.Is(tc.plan.ProtocolError, cleanup) != tc.hasCleanup {
				t.Error(tc.plan.ProtocolError)
			}
		})
	}
	if body.closes != 1 {
		t.Fatal(body.closes)
	}
}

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

func TestExceptionExplicitStatusSkipsPrivateCause(t *testing.T) {
	var inner *owscore.Error
	domain := owscore.Fail(owscore.NotFound, "COVERAGE", "Missing coverage")
	domain.Cause = inner
	service := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
		return response.Payload{}, domain
	})
	policy := exception.Policy{}
	plan := service.Handle(t.Context(), http.MethodGet, validQuery)
	for _, p := range []*response.Plan{plan, wcs.EncodeException(domain, policy), wcs.EncodeException(plan.ProtocolError, policy)} {
		checkException(t, p, 404, "CoverageNotDefined", "COVERAGE")
	}
}

func TestExceptionExplicitDomainWithJoinedCause(t *testing.T) {
	primary := errors.New("private reader")
	domain := owscore.Fail(owscore.NotFound, "COVERAGE", "Missing coverage")
	for _, cleanup := range []error{owscore.Invalid("cleanup"), owscore.Fail(domain.Kind, domain.Locator, domain.Message)} {
		domain.Cause = errors.Join(primary, cleanup)
		joined := errors.Join(domain, context.DeadlineExceeded)
		for _, err := range []error{domain, joined, owscore.PublicError(joined)} {
			plan := wcs.EncodeException(err, exception.Policy{})
			report := checkException(t, plan, 404, "CoverageNotDefined", "COVERAGE")
			if !strings.Contains(report, domain.Message) || !errors.Is(plan.ProtocolError, primary) || !errors.Is(plan.ProtocolError, cleanup) {
				t.Fatalf("report=%s diagnostic=%v", report, plan.ProtocolError)
			}
		}
	}
}

func TestExceptionReusedDiagnostics(t *testing.T) {
	invalid := owscore.Invalid("INPUT")
	for _, joined := range []error{errors.Join(invalid, context.DeadlineExceeded), errors.Join(context.DeadlineExceeded, invalid)} {
		public := owscore.PublicError(joined)
		outer := owscore.Fail(owscore.NotFound, "COVERAGE", "Missing coverage")
		outer.Cause = public.Cause
		public.Message = "replacement"
		for _, tc := range []struct {
			err    *owscore.Error
			status int
			code   string
		}{
			{outer, 404, "CoverageNotDefined"},
			{public, 400, "InvalidParameterValue"},
		} {
			service := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
				return response.Payload{}, tc.err
			})
			policy := exception.Policy{}
			plan := service.Handle(t.Context(), http.MethodGet, validQuery)
			for _, p := range []*response.Plan{plan, wcs.EncodeException(tc.err, policy), wcs.EncodeException(plan.ProtocolError, policy)} {
				report := checkException(t, p, tc.status, tc.code, tc.err.Locator)
				if !strings.Contains(report, tc.err.Message) || !errors.Is(p.ProtocolError, invalid) || !errors.Is(p.ProtocolError, context.DeadlineExceeded) {
					t.Fatalf("report=%s diagnostic=%v", report, p.ProtocolError)
				}
			}
		}
	}
}

func TestExceptionCleanupDeadlineRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name             string
		primary, cleanup error
		status           int
	}{
		{"domain", owscore.Fail(owscore.Internal, "", "internal"), context.DeadlineExceeded, 500},
		{"reader", errors.New("private reader"), context.DeadlineExceeded, 500},
		{"reader with invalid cleanup", errors.New("private reader"), owscore.Invalid("cleanup"), 500},
		{"timeout with invalid cleanup", context.DeadlineExceeded, owscore.Invalid("cleanup"), 504},
		{"timeout with typed nil cleanup", context.DeadlineExceeded, (*owscore.Error)(nil), 504},
		{"reader with cleanup cause", errors.New("private reader"), &owscore.Error{Kind: owscore.Unavailable, Message: "cleanup", Cause: context.DeadlineExceeded}, 500},
		{"timeout with cleanup cause", context.DeadlineExceeded, &owscore.Error{Kind: owscore.Unavailable, Message: "cleanup", Cause: context.DeadlineExceeded}, 504},
		{"timeout", context.DeadlineExceeded, errors.New("private cleanup"), 504},
		{"reader timeout with multiple causes", readerTimeout{errors.Join(errors.New("first"), errors.New("second"))}, owscore.Invalid("cleanup"), 504},
		{"domain timeout", &owscore.Error{Kind: owscore.Internal, Message: "internal", Cause: context.DeadlineExceeded}, errors.New("private cleanup"), 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &watchedBody{Reader: strings.NewReader("tiff"), closeErr: tc.cleanup}
			s := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
				return response.Stream("image/tiff", body, 4), tc.primary
			})
			policy := exception.Policy{}
			want := checkException(t, wcs.EncodeException(tc.primary, policy), tc.status, "NoApplicableCode", "")
			plan := s.Handle(t.Context(), http.MethodGet, validQuery)
			joined := errors.Join(tc.primary, tc.cleanup)
			for _, path := range []struct {
				name string
				plan *response.Plan
			}{
				{"service", plan},
				{"direct", wcs.EncodeException(joined, policy)},
				{"public", wcs.EncodeException(owscore.PublicError(joined), policy)},
				{"wrapped public", wcs.EncodeException(fmt.Errorf("wrapped: %w", owscore.PublicError(joined)), policy)},
				{"repeat", wcs.EncodeException(plan.ProtocolError, policy)},
			} {
				t.Run(path.name, func(t *testing.T) {
					got := checkException(t, path.plan, tc.status, "NoApplicableCode", "")
					if got != want || !errors.Is(path.plan.ProtocolError, tc.primary) || !errors.Is(path.plan.ProtocolError, tc.cleanup) {
						t.Errorf("report=%s diagnostic=%v", got, path.plan.ProtocolError)
					}
				})
			}
			if body.closes != 1 {
				t.Errorf("closes=%d", body.closes)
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

type missingCoverage struct{ error }

func (e missingCoverage) Unwrap() []error { return []error{e.error} }
func (e missingCoverage) As(target any) bool {
	p, ok := target.(**owscore.Error)
	if ok {
		*p = owscore.Fail(owscore.NotFound, "COVERAGE", "missing")
	}
	return ok
}

type readerTimeout struct{ error }

func (e readerTimeout) Is(target error) bool { return target == context.DeadlineExceeded }
func (e readerTimeout) Unwrap() error        { return e.error }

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
