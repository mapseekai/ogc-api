// Package errutil distinguishes primary failures from additional diagnostics.
package errutil

import (
	"errors"
	"io"

	"github.com/mapseekai/ogc-api/common"
)

// WithCleanup preserves the primary API status while retaining both causes.
func WithCleanup(primary, cleanup error) error {
	if cleanup == nil {
		return primary
	}
	if primary == nil {
		return cleanup
	}
	public := *common.PublicError(primary)
	public.Cause = errors.Join(primary, cleanup)
	return &public
}

// IsEOF accepts a wrapped end of iteration only when there is no other failure.
func IsEOF(err error) bool {
	for err != nil {
		if err == io.EOF {
			return true
		}
		if group, ok := err.(interface{ Unwrap() []error }); ok {
			children := group.Unwrap()
			for _, child := range children {
				if !IsEOF(child) {
					return false
				}
			}
			return len(children) != 0
		}
		err = errors.Unwrap(err)
	}
	return false
}
