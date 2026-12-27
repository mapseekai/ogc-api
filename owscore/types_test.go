package owscore_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/mapseekai/ogc-api/owscore"
)

func TestNumericVersions(t *testing.T) {
	a, err := owscore.ParseVersion("1.10.0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := owscore.ParseVersion("1.9.0")
	if err != nil {
		t.Fatal(err)
	}
	if a.Compare(b) <= 0 {
		t.Fatal("versions compared lexically")
	}
	for _, value := range []string{"1.0", "-1.0.0", "1.0.NaN", "4294967296.0.0"} {
		t.Run(value, func(t *testing.T) {
			if _, err := owscore.ParseVersion(value); err == nil {
				t.Fatal(value)
			}

		})
	}
}

func TestTypedNilPublicErrorIsInternalFailure(t *testing.T) {
	var cause *owscore.Error
	for _, input := range []error{cause, errors.Join(cause, owscore.Invalid("cleanup"))} {
		result := owscore.PublicError(input)
		if result == nil || result.Kind != owscore.Internal || !errors.Is(result, cause) {
			t.Fatalf("invalid public failure: %v", result)
		}
	}
}

func TestPublicErrorJoinedDiagnostics(t *testing.T) {
	primary := errors.New("private reader")
	domain := owscore.Invalid("cleanup")
	joined := errors.Join(primary, domain)
	domainFirst := errors.Join(domain, primary)
	for _, tc := range []struct {
		name string
		err  error
	}{{"joined", joined}, {"wrapped", fmt.Errorf("wrapped: %w", joined)}, {"domain first", domainFirst}} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.err
			public := owscore.PublicError(err)
			if public == domain || public.Kind != domain.Kind || public.Message != domain.Message || public.Locator != domain.Locator {
				t.Fatalf("unexpected projection: %+v", public)
			}
			if domain.Cause != nil || owscore.PublicError(public) != public ||
				!errors.Is(public, err) || !errors.Is(public, primary) || !errors.Is(public, domain) {
				t.Fatal("lost original error or changed domain error")
			}
			if err == domainFirst && public.Cause != domainFirst {
				t.Fatal("a primary domain error needs no extra diagnostic wrapper")
			}
		})
	}
}
