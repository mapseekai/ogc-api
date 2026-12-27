package adaptertest

import (
	"net/http"
	"testing"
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
