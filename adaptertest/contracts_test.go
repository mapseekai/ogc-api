package adaptertest

import (
	"net/http"
	"testing"
)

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
