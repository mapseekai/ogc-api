package wcs

import (
	"context"
	"errors"
	"net/http"

	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

const (
	// ExceptionMediaType is the WCS 1.0.0 media type for service reports.
	ExceptionMediaType = "application/vnd.ogc.se_xml"
	// CoverageNotDefined indicates that a requested offering is unavailable.
	CoverageNotDefined owscore.Kind = "CoverageNotDefined"

	exceptionNamespace = "http://www.opengis.net/ogc"
	exceptionFallback  = `<?xml version="1.0" encoding="UTF-8"?><ServiceExceptionReport xmlns="http://www.opengis.net/ogc" version="1.2.0"><ServiceException code="NoApplicableCode">The service could not complete the request</ServiceException></ServiceExceptionReport>`
)

// EncodeException applies the same policy as Service.Handle to an early host
// failure. Invalid policy output or an oversized report produces a bounded
// generic 500. The caller owns the plan and must finish it.
func EncodeException(err error, policy exception.Policy) *response.Plan {
	return exceptionPlan(0, err, policy)
}

func exceptionPlan(status int, err error, policy exception.Policy) *response.Plan {
	e := owscore.PublicError(err)
	// A joined cleanup timeout belongs in diagnostics. Only the primary
	// protocol error and its own cause determine the response status.
	var primary *owscore.Error
	if !errors.As(err, &primary) || primary == nil {
		primary = e
	}
	code, defaultStatus := classifyException(primary)
	if status == 0 {
		status = defaultStatus
	}
	d := exception.Details{Code: string(code), Status: status, IncludeLocator: e.Locator != "", Locator: e.Locator, ContentType: ExceptionMediaType, Message: e.Message}
	version := policy.Version
	if version == "" {
		version = "1.2.0"
	}
	var data []byte
	encodeErr := policy.Validate(owscore.WCS)
	if encodeErr == nil {
		d, encodeErr = policy.Apply(owscore.Meta{Protocol: owscore.WCS, Version: Version, Binding: owscore.KVP}, e.Kind, d)
	}
	if encodeErr == nil {
		w := xmlutil.New(64 << 10)
		w.Start("ServiceExceptionReport", xmlutil.A("xmlns", exceptionNamespace), xmlutil.A("version", version))
		attrs := []xmlutil.Attr{xmlutil.A("code", d.Code)}
		if d.IncludeLocator {
			attrs = append(attrs, xmlutil.A("locator", d.Locator))
		}
		w.Element("ServiceException", d.Message, attrs...)
		w.End()
		data, encodeErr = w.Bytes()
	}
	if encodeErr != nil {
		d.Status, d.ContentType, data = http.StatusInternalServerError, ExceptionMediaType, []byte(exceptionFallback)
	}
	plan := response.New(d.Status, response.Bytes(d.ContentType, data))
	plan.ProtocolError = e
	plan.Headers["Cache-Control"] = "no-store"
	return plan
}

func classifyException(e *owscore.Error) (owscore.Kind, int) {
	switch e.Kind {
	case CoverageNotDefined, owscore.NotFound:
		return CoverageNotDefined, http.StatusNotFound
	case owscore.MissingParameter, owscore.InvalidParameter, owscore.UnsupportedOperation, owscore.InvalidFormat:
		return e.Kind, http.StatusBadRequest
	case owscore.TooLarge:
		return owscore.InvalidParameter, http.StatusRequestURITooLong
	case owscore.InvalidCRS:
		return owscore.InvalidParameter, http.StatusBadRequest
	case owscore.Forbidden:
		return owscore.Internal, http.StatusForbidden
	case owscore.Unavailable:
		return owscore.Internal, http.StatusServiceUnavailable
	}
	if errors.Is(e, context.DeadlineExceeded) {
		return owscore.Internal, http.StatusGatewayTimeout
	}
	return owscore.Internal, http.StatusInternalServerError
}

func coverageUnavailable() *owscore.Error {
	return owscore.Fail(CoverageNotDefined, "COVERAGE", "The requested coverage is unavailable")
}
