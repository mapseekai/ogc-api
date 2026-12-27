// Package nethttp contains HTTP glue shared only by the repository examples.
package nethttp

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
)

// Handler serves a fixed WMS or WMTS endpoint. The host chooses the protocol,
// binding and trusted scope when mounting the route. The handler finishes each
// response plan after writing the body or encountering a transport error.
func Handler(engine *server.Engine, endpoint server.Endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plan, err := engine.Handle(r.Context(), server.Input{
			Method: r.Method, RawQuery: r.URL.RawQuery, EscapedPath: r.URL.EscapedPath(), Accept: strings.Join(r.Header.Values("Accept"), ", "),
			IfNoneMatch: strings.Join(r.Header.Values("If-None-Match"), ", "), AcceptEncoding: strings.Join(r.Header.Values("Accept-Encoding"), ", "),
			Protocol: endpoint.Protocol, Binding: endpoint.Binding, Scope: endpoint.Scope,
		})
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		writePlan(w, r, plan)
	}
}

// APIHandler connects a resource-oriented engine to net/http. Scope is trusted host context.
func APIHandler(engine *api.Engine, scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plan, err := engine.Handle(r.Context(), api.Input{
			Method: r.Method, EscapedPath: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery,
			Accept: strings.Join(r.Header.Values("Accept"), ", "), IfNoneMatch: strings.Join(r.Header.Values("If-None-Match"), ", "),
			AcceptEncoding: strings.Join(r.Header.Values("Accept-Encoding"), ", "),
			ContentType:    r.Header.Get("Content-Type"), Prefer: strings.Join(r.Header.Values("Prefer"), ", "),
			Body: r.Body, Scope: scope,
		})
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		writePlan(w, r, plan)
	}
}

func writePlan(w http.ResponseWriter, r *http.Request, plan *response.Plan) {
	body := &countingReader{Reader: plan.Body}
	defer func() {
		// Finish is idempotent; this fallback also cleans up a panicking Reader.
		_ = plan.Finish(body.n, errors.New("transport interrupted before completion"))
	}()
	for key, value := range plan.Headers {
		if strings.EqualFold(key, "Vary") {
			value = response.MergeVary(append(w.Header().Values("Vary"), value)...)
		}
		w.Header().Set(key, value)
	}
	w.WriteHeader(plan.Status)
	if r.Method == http.MethodHead || plan.Status == http.StatusNoContent || plan.Status == http.StatusNotModified {
		_ = plan.Finish(0, nil) // Cleanup errors are delivered to the observer.
		return
	}
	_, sendErr := io.Copy(w, body)
	if err := plan.Finish(body.n, sendErr); err != nil {
		// Headers are committed: abort the transfer instead of appending XML.
		panic(http.ErrAbortHandler)
	}
}

// io.Copy reports bytes written. A failed write can consume only part of a read.
type countingReader struct {
	io.Reader
	n int64
}

func (r *countingReader) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	r.n += int64(n)
	return n, err
}
