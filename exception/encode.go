// Package exception serializes protocol errors; it never exposes private causes.
package exception

import (
	"fmt"
	"strings"

	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

// Policy customizes one protocol's exception report. An empty Version selects the
// default report version. Customize receives the default wire fields and may be
// called concurrently by a host. Its inputs contain no private cause.
type Policy struct {
	Version   string
	Customize func(owscore.Meta, owscore.Kind, Details) Details
}

// Details contains the editable public fields of an exception response.
// IncludeLocator controls the presence of the locator attribute, even when its
// value is empty. The legacy WMS 1.0.0 report has neither code nor locator.
type Details struct {
	Code           string
	Locator        string
	IncludeLocator bool
	ContentType    string
	Status         int
}

// Encode maps a non-nil error to a bounded version/binding-specific response plan.
// Private causes are never serialized. The caller must finish the returned plan;
// a non-nil returned error means no response could be encoded.
func Encode(meta owscore.Meta, err error) (*response.Plan, error) {
	return EncodeWithPolicy(meta, err, Policy{})
}

// EncodeWithPolicy maps a non-nil error to the selected exception report and
// HTTP response. It preserves the original protocol error for diagnostics.
func EncodeWithPolicy(meta owscore.Meta, err error, policy Policy) (plan *response.Plan, resultErr error) {
	e := owscore.PublicError(err)
	defer func() {
		if plan != nil {
			plan.ProtocolError = e
		}
	}()
	if meta.Protocol != owscore.WMS && meta.Protocol != owscore.WMTS {
		return response.New(Status(meta, e), response.Bytes("text/plain; charset=utf-8", []byte(e.Message))), nil
	}
	version, details, err := exceptionDetails(meta, e, policy)
	if err != nil {
		return nil, err
	}
	w := xmlutil.New(64 << 10)
	if meta.Protocol == owscore.WMTS {
		w.Start("ows:ExceptionReport", xmlutil.A("xmlns:ows", "http://www.opengis.net/ows/1.1"), xmlutil.A("version", version))
		attrs := []xmlutil.Attr{xmlutil.A("exceptionCode", details.Code)}
		if details.IncludeLocator {
			attrs = append(attrs, xmlutil.A("locator", details.Locator))
		}
		w.Start("ows:Exception", attrs...)
		w.Element("ows:ExceptionText", e.Message)
		w.End()
		w.End()
	} else if version == "1.0.0" {
		w.Element("WMTException", e.Message, xmlutil.A("version", version))
	} else {
		attrs := []xmlutil.Attr{xmlutil.A("version", version)}
		if version == "1.3.0" {
			attrs = append(attrs, xmlutil.A("xmlns", "http://www.opengis.net/ogc"))
		}
		w.Start("ServiceExceptionReport", attrs...)
		attrs = nil
		if details.Code != "" {
			attrs = append(attrs, xmlutil.A("code", details.Code))
		}
		if details.IncludeLocator {
			attrs = append(attrs, xmlutil.A("locator", details.Locator))
		}
		w.Element("ServiceException", e.Message, attrs...)
		w.End()
	}
	data, encodeErr := w.Bytes()
	if encodeErr != nil {
		return nil, encodeErr
	}
	return response.New(details.Status, response.Bytes(details.ContentType, data)), nil
}

// Validate checks whether Version is available for the selected protocol.
func (p Policy) Validate(protocol owscore.Protocol) error {
	if p.Version == "" {
		return nil
	}
	switch protocol {
	case owscore.WMS:
		switch p.Version {
		case "1.0.0", "1.1.0", "1.1.1", "1.3.0":
			return nil
		}
	case owscore.WMTS:
		if p.Version == "1.0.0" || p.Version == "1.1.0" {
			return nil
		}
	}
	return fmt.Errorf("unsupported %s exception report version %q", protocol, p.Version)
}

// Status chooses an HTTP status from protocol, binding and a non-nil domain error.
// WMS protocol exceptions can use 200, so callers must not infer business success from status alone.
func Status(meta owscore.Meta, e *owscore.Error) int {
	switch e.Kind {
	case owscore.Internal:
		return 500
	case owscore.Unavailable:
		return 503
	case owscore.Forbidden:
		return 403
	case owscore.NotAcceptable:
		return 406
	case owscore.TooLarge:
		return 414
	}
	if meta.Protocol == owscore.WMS {
		return 200
	}
	if e.Kind == owscore.UnsupportedOperation {
		return 501
	}
	if meta.Binding == owscore.REST || e.Kind == owscore.NotFound {
		return 404
	}
	return 400
}

// StatusWithPolicy returns the exception's HTTP status without encoding XML.
// It can be used for the WMS 1.0.0 bodyless image-exception path.
func StatusWithPolicy(meta owscore.Meta, e *owscore.Error, policy Policy) (int, error) {
	if meta.Protocol != owscore.WMS && meta.Protocol != owscore.WMTS {
		return Status(meta, e), nil
	}
	_, details, err := exceptionDetails(meta, e, policy)
	if err != nil {
		return 0, err
	}
	return details.Status, nil
}

func exceptionDetails(meta owscore.Meta, e *owscore.Error, policy Policy) (string, Details, error) {
	details := Details{Locator: e.Locator, ContentType: "text/xml", Status: Status(meta, e)}
	version := policy.Version
	if err := policy.Validate(meta.Protocol); err != nil {
		return "", Details{}, err
	}
	if meta.Protocol == owscore.WMTS {
		if version == "" {
			version = "1.1.0"
		}
		details.Code = wmtsCode(e.Kind)
		details.IncludeLocator = e.Locator != "" && e.Kind != owscore.VersionMismatch &&
			e.Kind != owscore.InvalidUpdateSequence && details.Code != "NoApplicableCode"
	} else {
		if version == "" {
			version = meta.Version
			switch version {
			case "1.0.0", "1.1.0", "1.1.1", "1.3.0":
			default:
				version = "1.3.0"
			}
		}
		details.Code = wmsCode(version, e.Kind)
		details.IncludeLocator = version == "1.3.0" && e.Locator != ""
		if version == "1.1.0" || version == "1.1.1" {
			details.ContentType = "application/vnd.ogc.se_xml"
		}
	}
	if policy.Customize != nil {
		details = policy.Customize(meta, e.Kind, details)
		if details.Status < 200 || details.Status > 599 || details.Status == 204 ||
			details.Status == 205 || details.Status == 304 {
			return "", Details{}, fmt.Errorf("invalid exception HTTP status %d", details.Status)
		}
		if strings.ContainsRune(details.ContentType, 0) ||
			owscore.ValidateFormats([]string{details.ContentType}) != nil {
			return "", Details{}, fmt.Errorf("invalid exception media type")
		}
		if meta.Protocol == owscore.WMTS && details.Code == "" {
			return "", Details{}, fmt.Errorf("WMTS exception code is required")
		}
	}
	return version, details, nil
}

func wmtsCode(kind owscore.Kind) string {
	switch kind {
	case owscore.MissingDimension:
		return "MissingParameterValue"
	case owscore.LayerNotDefined, owscore.StyleNotDefined, owscore.InvalidFormat, owscore.InvalidDimension, owscore.NotFound, owscore.InvalidCRS:
		return "InvalidParameterValue"
	case owscore.Forbidden, owscore.NotAcceptable, owscore.TooLarge, owscore.Internal, owscore.Unavailable:
		return "NoApplicableCode"
	default:
		return string(kind)
	}
}
func wmsCode(version string, kind owscore.Kind) string {
	switch kind {
	case owscore.InvalidCRS:
		if version == "1.3.0" {
			return "InvalidCRS"
		}
		return "InvalidSRS"
	case owscore.PointOutOfRange:
		if version == "1.3.0" {
			return "InvalidPoint"
		}
	case owscore.LayerNotDefined, owscore.StyleNotDefined, owscore.InvalidFormat, owscore.LayerNotQueryable, owscore.InvalidDimension, owscore.MissingDimension, owscore.CurrentUpdateSequence, owscore.InvalidUpdateSequence:
		return string(kind)
	case owscore.UnsupportedOperation:
		if version == "1.3.0" {
			return "OperationNotSupported"
		}
	}
	return ""
}
