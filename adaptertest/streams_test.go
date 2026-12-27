package adaptertest

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAdmissionAfterFinishNotification(t *testing.T) {
	var calls atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "SERVICE=WMTS&REQUEST=GetCapabilities" || r.Header.Get("If-None-Match") != "" {
			t.Errorf("unexpected admission probe %s %s", r.Method, r.URL)
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer host.Close()

	waitForAdmission(t, host.URL)
	if got := calls.Load(); got != 2 {
		t.Fatalf("got %d admission probes, want 2", got)
	}
}
