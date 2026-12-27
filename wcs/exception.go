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
	e := exceptionFailure(err)
	code, defaultStatus := classifyException(e)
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

// PublicError preserves the full diagnostic chain. For a projected join,
// use only the first branch for the response, including on re-encoding.
func exceptionFailure(err error) *owscore.Error {
	public := owscore.PublicError(err)
	if group, ok := public.Cause.(interface{ OWSPrimary(*owscore.Error) error }); ok {
		if first := group.OWSPrimary(public); first != nil {
			result := *owscore.PublicError(first)
			result.Cause = err
			return &result
		}
	}
	return public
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
	if primaryDeadline(e.Cause) {
		return owscore.Internal, http.StatusGatewayTimeout
	}
	return owscore.Internal, http.StatusInternalServerError
}

// Match like errors.Is along the primary path only. A Reader can report a
// timeout itself even when it wraps a group of lower-level failures.
func primaryDeadline(err error) bool {
	for err != nil {
		if err == context.DeadlineExceeded {
			return true
		}
		if match, ok := err.(interface{ Is(error) bool }); ok && match.Is(context.DeadlineExceeded) {
			return true
		}
		if group, ok := err.(interface{ Unwrap() []error }); ok {
			branches := group.Unwrap()
			if len(branches) == 0 {
				return false
			}
			err = branches[0]
		} else {
			err = errors.Unwrap(err)
		}
	}
	return false
}

func coverageUnavailable() *owscore.Error {
	return owscore.Fail(CoverageNotDefined, "COVERAGE", "The requested coverage is unavailable")
}
