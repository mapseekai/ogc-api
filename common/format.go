package common

import (
	"mime"
	"strconv"
	"strings"
)

// Negotiate chooses an offered media type. An explicit f parameter takes precedence.
// Accept quality uses the most specific matching range; q=0 exclusions are respected.
func Negotiate(accept, format string, offered []string) (string, error) {
	if format != "" {
		for _, media := range offered {
			if matchesFormat(format, media) {
				return media, nil
			}
		}
		return "", Invalid("f")
	}
	if accept == "" {
		if len(offered) > 0 {
			return offered[0], nil
		}
		return "", notAcceptable()
	}
	ranges, err := parseAccept(accept)
	if err != nil {
		return "", err
	}
	best, bestQ := "", 0.0
	for _, offeredType := range offered {
		media, mediaParams, err := mime.ParseMediaType(offeredType)
		if err != nil {
			continue
		}
		specificity, quality := -1, 0.0
		for _, candidate := range ranges {
			score := -1
			switch {
			case candidate.media == media:
				score = 2
			case candidate.media == strings.SplitN(media, "/", 2)[0]+"/*":
				score = 1
			case candidate.media == "*/*":
				score = 0
			}
			if score < 0 {
				continue
			}
			matches := true
			for name, value := range candidate.params {
				if actual, ok := mediaParams[name]; !ok || actual != value {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			score = score*100 + len(candidate.params)
			if score > specificity || (score == specificity && candidate.quality > quality) {
				specificity, quality = score, candidate.quality
			}
		}
		if quality > bestQ {
			best, bestQ = offeredType, quality
		}
	}
	if best == "" {
		return "", notAcceptable()
	}
	return best, nil
}

// NegotiateIntersection requires an offered representation to satisfy both f
// and Accept. An unknown f returns 400 before Accept exclusions return 406.
func NegotiateIntersection(accept, format string, offered []string) (string, error) {
	if format == "" {
		return Negotiate(accept, "", offered)
	}
	var candidates []string
	for _, media := range offered {
		if matchesFormat(format, media) {
			candidates = append(candidates, media)
		}
	}
	if len(candidates) == 0 {
		return "", Invalid("f")
	}
	return Negotiate(accept, "", candidates)
}

func matchesFormat(format, media string) bool {
	return format == media || format == formatAlias(media) || (format == "json" && media == GeoJSON)
}

type mediaRange struct {
	media   string
	params  map[string]string
	quality float64
}

func parseAccept(raw string) ([]mediaRange, error) {
	if len(raw) > 8192 {
		return nil, notAcceptable()
	}
	var ranges []mediaRange
	start, quoted, escaped := 0, false, false
	for i := 0; i <= len(raw); i++ {
		if i < len(raw) {
			c := raw[i]
			if escaped {
				escaped = false
				continue
			}
			if quoted && c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				quoted = !quoted
			}
			if c != ',' || quoted {
				continue
			}
		}
		item := strings.TrimSpace(raw[start:i])
		start = i + 1
		// RFC 9110 section 5.6.1.2 permits empty list elements. The header byte
		// limit above bounds the number we can skip.
		if item == "" {
			continue
		}
		media, params, err := mime.ParseMediaType(item)
		if err != nil || !strings.Contains(media, "/") {
			return nil, notAcceptable()
		}
		quality := 1.0
		if rawQ, ok := params["q"]; ok {
			quality, err = strconv.ParseFloat(rawQ, 64)
			if err != nil || !(quality >= 0 && quality <= 1) {
				return nil, notAcceptable()
			}
			delete(params, "q")
		}
		ranges = append(ranges, mediaRange{media: media, params: params, quality: quality})
	}
	return ranges, nil
}

func formatAlias(media string) string {
	switch media {
	case JSON:
		return "json"
	case GeoJSON:
		return "geojson"
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpeg"
	case "image/tiff":
		return "tiff"
	case "application/vnd.mapbox-vector-tile":
		return "mvt"
	case "application/prs.coverage+json":
		return "covjson"
	default:
		return ""
	}
}

func notAcceptable() *Error {
	return &Error{Status: 406, Code: "NotAcceptable", Description: "No acceptable representation is available"}
}
