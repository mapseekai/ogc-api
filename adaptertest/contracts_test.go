package adaptertest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/server"
)

func TestStreamHeadContract(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		length int64
		header string
		reads  int32
		valid  bool
	}{
		{"known", 200, 13, "13", 0, true}, {"unknown", 200, -1, "", 0, true},
		{"status", 202, 13, "13", 0, false}, {"length", 200, 13, "1", 0, false},
		{"missing", 200, 13, "", 0, false}, {"invented", 200, -1, "0", 0, false}, {"consumed", 200, 13, "13", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := &http.Response{StatusCode: tc.status, Header: make(http.Header)}
			if tc.header != "" {
				result.Header.Set("Content-Length", tc.header)
			}
			if err := checkStreamHead(result, tc.length, tc.reads); (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}

func TestConditionalResultsDecodedParams(t *testing.T) {
	testConditionalResults(t, func(t *testing.T, engine *server.Engine) string {
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Decoded adapters supply no raw query, including for the admission probe.
			params, err := kvp.FromValues(r.URL.Query(), owscore.Limits{})
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			input := server.Input{
				Method:         r.Method,
				EscapedPath:    r.URL.EscapedPath(),
				Accept:         strings.Join(r.Header.Values("Accept"), ", "),
				IfNoneMatch:    r.Header.Get("If-None-Match"),
				AcceptEncoding: r.Header.Get("Accept-Encoding"),
			}
			if strings.HasPrefix(r.URL.Path, "/tiles/") {
				input.Protocol, input.Binding = owscore.WMTS, owscore.REST
			}
			plan, err := engine.HandleParams(r.Context(), input, params)
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			for key, value := range plan.Headers {
				w.Header().Set(key, value)
			}
			w.Header().Add("Vary", "X-API-Key, X-Tenant")
			w.WriteHeader(plan.Status)
			var n int64
			switch {
			case r.Method == http.MethodHead || plan.Status == http.StatusNoContent || plan.Status == http.StatusNotModified:
			case plan.Length >= 0:
				// The client can close the connection as soon as it receives Content-Length bytes.
				n, err = io.CopyN(w, plan.Body, plan.Length)
			default:
				n, err = io.Copy(w, plan.Body)
			}
			if err := plan.Finish(n, err); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(host.Close)
		return host.URL
	})
}

func TestVaryField(t *testing.T) {
	for _, tc := range []struct {
		values []string
		want   bool
	}{
		{[]string{"Authorization, Accept-Encoding", "X-API-Key, X-Tenant"}, false},
		{[]string{"X-Accept, Accept-Language"}, false},
		{[]string{"Authorization, Accept-Encoding", "X-API-Key, \taCcEpT , X-Tenant"}, true},
		{[]string{"Authorization", "aCcEpT"}, true},
		{[]string{"Accept, Accept-Encoding"}, true},
	} {
		if hasVary(http.Header{"Vary": tc.values}, "Accept") != tc.want {
			t.Errorf("Vary %q: want Accept=%v", tc.values, tc.want)
		}
	}
}
