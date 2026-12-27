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
	result := owscore.PublicError(cause)
	if result == nil || result.Kind != owscore.Internal {
		t.Fatalf("invalid public failure: %v", result)
	}
}

func TestPublicErrorJoinedDiagnostics(t *testing.T) {
	primary := errors.New("private reader")
	domain := owscore.Invalid("cleanup")
	joined := errors.Join(primary, domain)
	domainFirst := errors.Join(domain, primary)
	for _, err := range []error{joined, fmt.Errorf("wrapped: %w", joined), domainFirst} {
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
	}
}
