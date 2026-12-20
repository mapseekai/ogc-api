package common_test

import (
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/common"
)

func TestContentNegotiation(t *testing.T) {
	tests := []struct {
		accept  string
		offered []string
		want    string
	}{
		{"", []string{common.JSON}, common.JSON},
		{"application/json;q=0,*/*;q=1", []string{common.JSON}, ""},
		{"application/json;q=0,*/*;q=1", []string{common.JSON, "image/png"}, "image/png"},
		{"image/*;q=0.5,application/json;q=0.8", []string{"image/png", common.JSON}, common.JSON},
		{"application/json;q=NaN", []string{common.JSON}, ""},
		{"text/html", []string{common.JSON}, ""},
		{`application/json;q=0, application/json;profile=""`, []string{common.JSON}, ""},
		{`application/json;q=0, application/json;profile=""`, []string{common.JSON, `application/json;profile=""`}, `application/json;profile=""`},
		{`application/json;profile="";q=0, */*`, []string{common.JSON}, common.JSON},
		{`application/json;profile="x"`, []string{common.JSON}, ""},
		{", application/json", []string{common.JSON}, common.JSON},
		{"application/json, ", []string{common.JSON}, common.JSON},
		{"text/html, ,\t, application/json", []string{common.JSON}, common.JSON},
		{"*/*,,application/json;q=0,", []string{common.JSON}, ""},
		{`, application/json;profile="a,b", ,`, []string{`application/json;profile="a,b"`}, `application/json;profile="a,b"`},
		{", ,", []string{common.JSON}, ""},
		{"application/json, invalid", []string{common.JSON}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.accept, func(t *testing.T) {
			got, err := common.Negotiate(tt.accept, "", tt.offered)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("got %s %v, want %s", got, err, tt.want)
			}
		})
	}
	if got, err := common.Negotiate("text/html", "json", []string{common.GeoJSON}); err != nil || got != common.GeoJSON {
		t.Fatal(got, err)
	}
}

func TestAcceptLimitIncludesEmptyElements(t *testing.T) {
	const limit = 8192
	header := strings.Repeat(",", limit-len(common.JSON)) + common.JSON
	offered := []string{common.JSON}
	if got, err := common.Negotiate(header, "", offered); err != nil || got != common.JSON {
		t.Fatalf("at limit: got %q, %v", got, err)
	}
	if _, err := common.Negotiate(header+",", "", offered); err == nil {
		t.Error("accepted an oversized header")
	}
}

func TestNegotiateIntersection(t *testing.T) {
	for _, tc := range []struct {
		accept, format, want string
		status               int
	}{
		{"", "json", common.JSON, 0}, {"*/*", "geojson", common.GeoJSON, 0}, {"application/*", "", common.JSON, 0},
		{"application/json;q=0,*/*", "json", common.GeoJSON, 0},
		{"application/geo+json;q=0,*/*", "geojson", "", 406},
		{"text/plain", "json", "", 406}, {"text/plain", "bogus", "", 400},
	} {
		got, err := common.NegotiateIntersection(tc.accept, tc.format, []string{common.JSON, common.GeoJSON})
		if got != tc.want || (err == nil) != (tc.status == 0) || err != nil && common.PublicError(err).Status != tc.status {
			t.Errorf("%+v got %s %v", tc, got, err)
		}
	}
}
