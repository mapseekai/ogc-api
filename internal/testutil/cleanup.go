// Package testutil checks cleanup errors in protocol and adapter tests.
package testutil

import (
	"io"
	"testing"

	"github.com/mapseekai/ogc-api/response"
)

// Close reports a cleanup failure without interrupting other test assertions.
func Close(t testing.TB, resource io.Closer) {
	t.Helper()
	if err := resource.Close(); err != nil {
		t.Errorf("close %T: %v", resource, err)
	}
}

// Finish releases a plan when the test does not simulate sending a response.
func Finish(t testing.TB, plan *response.Plan) {
	t.Helper()
	if err := plan.Finish(0, nil); err != nil {
		t.Errorf("finish response: %v", err)
	}
}
