package errutil_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/errutil"
)

func TestWithCleanup(t *testing.T) {
	primary := common.Invalid("bbox")
	cleanup := context.DeadlineExceeded
	if errutil.WithCleanup(primary, nil) != primary || errutil.WithCleanup(nil, cleanup) != cleanup || errutil.WithCleanup(nil, nil) != nil {
		t.Fatal("single error identity changed")
	}
	err := errutil.WithCleanup(primary, cleanup)
	public := common.PublicError(err)
	if !errors.Is(err, primary) || !errors.Is(err, cleanup) || primary.Cause != nil || public.Status != primary.Status || public.Description != primary.Description {
		t.Fatal(err)
	}
}
func TestIsEOF(t *testing.T) {
	wrapped := fmt.Errorf("iterator: %w", io.EOF)
	for _, tc := range []struct {
		err  error
		done bool
	}{
		{nil, false}, {io.EOF, true}, {wrapped, true}, {errors.Join(wrapped, io.EOF), true},
		{io.ErrUnexpectedEOF, false}, {errors.Join(wrapped, context.Canceled), false},
		{fmt.Errorf("next: %w", errors.Join(io.ErrUnexpectedEOF, io.EOF)), false},
	} {
		if errutil.IsEOF(tc.err) != tc.done {
			t.Errorf("%v: expected done=%v", tc.err, tc.done)
		}
	}
}
