package response_test

import (
	"testing"

	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/response"
)

func TestRequiredEmptyMediaParameter(t *testing.T) {
	const want = `image/png;profile=""`
	for _, tc := range []struct {
		media string
		valid bool
	}{
		{"image/png", false}, {`image/png;profile="other"`, false},
		{want, true}, {`image/png;PROFILE="";extra=yes`, true},
	} {
		p := response.Bytes(tc.media, nil)
		if err := p.Validate(want); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.media, err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []response.State{response.NoContent, response.NotModified} {
		if err := (response.Payload{State: state}).ValidateResult(want); err != nil {
			t.Fatal(err)
		}
	}
}

func TestContractValidation(t *testing.T) {
	for _, media := range []string{"image/png\r\nX-Bad: yes", "broken", "text/plain"} {
		t.Run(media, func(t *testing.T) {
			p := response.Bytes(media, nil)
			if p.Validate("image/png") == nil {
				t.Fatal("bad content type accepted", media)
			}
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}

		})
	}
}

func TestResultValidation(t *testing.T) {
	for _, state := range []response.State{response.NotModified, response.NoContent} {
		p := response.Payload{State: state}
		if err := p.ValidateResult("image/png"); err != nil {
			t.Fatal(err)
		}
		if p.Validate("image/png") == nil {
			t.Fatal("legacy validation accepted bodyless state")
		}
		p.ContentType = "text/plain"
		if p.ValidateResult("image/png") == nil {
			t.Fatal("wrong result media accepted")
		}
		p.ContentType = "image/png"
		if err := p.ValidateResult("image/png"); err != nil {
			t.Fatal(err)
		}
		p.Length = 1
		if p.ValidateResult("image/png") == nil {
			t.Fatal("bodyless length accepted")
		}
	}
	for _, p := range []response.Payload{
		{}, {State: response.State(3)},
		{State: response.NoContent, Vary: "Accept\r\nX: yes"},
		{State: response.NotModified, Vary: "invalid field"},
		{State: response.NoContent, ContentEncoding: "gzip;"},
		{State: response.NotModified, Cache: response.Cache{ETag: "bad\n"}},
	} {
		if p.ValidateResult("") == nil {
			t.Fatalf("invalid result accepted: %#v", p)
		}
	}
	p := response.Bytes("image/png", nil)
	p.State = response.NoContent
	defer testutil.Close(t, p)
	if p.ValidateResult("") == nil {
		t.Fatal("body on bodyless result accepted")
	}
}
