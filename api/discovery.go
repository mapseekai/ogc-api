package api

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
)

const (
	openAPIMediaType = "application/vnd.oai.openapi+json;version=3.0"
	conformanceRel   = "http://www.opengis.net/def/rel/ogc/1.0/conformance"
)

// LandingPageDeclaration lists the links published at a trusted HTTP(S) BaseURL.
// Relations must contain one or more distinct values from self, service-desc,
// conformance, http://www.opengis.net/def/rel/ogc/1.0/conformance and data.
// SelfTrailingSlash affects only self. PreserveEmptyText includes empty title
// and description fields. A zero MaxDocumentBytes uses the engine default.
type LandingPageDeclaration struct {
	BaseURL, Title, Description string
	Relations                   []string
	SelfTrailingSlash           bool
	PreserveEmptyText           bool
	MaxDocumentBytes            int
}

// ConformanceDeclaration lists the HTTP(S) class URIs verified by the host.
// ConformsTo must be nonempty. A zero MaxDocumentBytes uses the engine default.
type ConformanceDeclaration struct {
	ConformsTo       []string
	MaxDocumentBytes int
}

// EncodeLandingPage returns owned JSON with links in declaration order.
// It does not build a catalog, register operations or generate OpenAPI.
// Inputs must remain stable during the call.
func EncodeLandingPage(d LandingPageDeclaration) ([]byte, error) {
	limit := d.MaxDocumentBytes
	if limit == 0 {
		limit = (Limits{}).Defaults().MaxDocumentBytes
	}
	if len(d.Relations) == 0 || len(d.Relations) > 5 {
		return nil, errors.New("expected one to five landing page relations")
	}
	base, err := publicDocumentBaseURL(d.BaseURL, limit)
	if err != nil {
		return nil, err
	}
	base = strings.TrimRight(base, "/")
	// Reject an oversized repeated prefix before allocating each href.
	if len(base) > limit/len(d.Relations) {
		return nil, jsonutil.ErrTooLarge
	}
	root := common.LandingPage{Title: d.Title, Description: d.Description, Links: make([]common.Link, 0, len(d.Relations))}
	for i, rel := range d.Relations {
		if slices.Contains(d.Relations[:i], rel) {
			return nil, errors.New("duplicate landing page relation")
		}
		link := common.Link{Rel: rel, Href: base, Type: common.JSON}
		switch rel {
		case "self":
			if d.SelfTrailingSlash {
				link.Href += "/"
			}
		case "service-desc":
			link.Href += "/api"
			link.Type = openAPIMediaType
		case "conformance", conformanceRel:
			link.Href += "/conformance"
		case "data":
			link.Href += "/collections"
		default:
			return nil, errors.New("unknown landing page relation")
		}
		root.Links = append(root.Links, link)
	}
	if d.PreserveEmptyText {
		return jsonutil.Marshal(explicitLandingPage(root), limit)
	}
	return jsonutil.Marshal(root, limit)
}

// EncodeConformance returns owned JSON with exactly the declared classes in
// order. It does not infer classes from a catalog or call any provider.
// Inputs must remain stable during the call.
func EncodeConformance(d ConformanceDeclaration) ([]byte, error) {
	limit := d.MaxDocumentBytes
	if limit == 0 {
		limit = (Limits{}).Defaults().MaxDocumentBytes
	}
	if len(d.ConformsTo) == 0 {
		return nil, errors.New("expected at least one conformance class")
	}
	remaining := jsonutil.Budget(limit)
	for _, class := range d.ConformsTo {
		if err := remaining.Take(len(class)); err != nil {
			return nil, err
		}
		u, err := parseConformanceClass(class)
		if err != nil {
			return nil, err
		}
		if u.Hostname() == "" {
			return nil, errors.New("conformance class URI requires a host name")
		}
	}
	return jsonutil.Marshal(common.Conformance{ConformsTo: d.ConformsTo}, limit)
}

func parseConformanceClass(class string) (*url.URL, error) {
	u, err := url.Parse(class)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.ContainsAny(class, " \r\n\t\x00") {
		return nil, errors.New("invalid conformance class URI")
	}
	return u, nil
}
