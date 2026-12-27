package server_test

import (
	"bytes"
	"context"
	"math"
	"testing"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
)

func TestEncodedProbeLimit(t *testing.T) {
	in := capabilities(owscore.WMS, "1.3.0")
	status, xml := call(t, engine(t, makeConfig(t)), in)
	if status != 200 {
		t.Fatal(status)
	}
	for _, length := range []int64{int64(len(xml)), -1} {
		for _, limit := range []int{len(xml) - 1, len(xml), math.MaxInt - 1, math.MaxInt} {
			cfg := makeConfig(t)
			cfg.CapabilitiesMode = server.Encoded
			cfg.Limits.MaxCapabilitiesBytes = limit
			var body *trackedBody
			cfg.EncodedCapabilities = func(context.Context, *server.CapabilitiesRequest) (response.Payload, error) {
				body = &trackedBody{Reader: bytes.NewReader(xml)}
				p := response.Stream("text/xml", body, length)
				p.Cache.ETag = `"v1"`
				return p, nil
			}
			e := engine(t, cfg)
			for _, condition := range []string{"", `"v1"`} {
				body = nil
				in.IfNoneMatch = condition
				want := 200
				if limit < len(xml) {
					want = 500
				} else if condition != "" {
					want = 304
				}
				got, data := call(t, e, in)
				if got != want || body == nil || body.closes != 1 || want == 200 && !bytes.Equal(xml, data) || want == 304 && len(data) != 0 {
					t.Errorf("length %d limit %d condition %q: got %d, want %d, body %+v", length, limit, condition, got, want, body)
				}
			}
		}
	}
}

func TestEncodedCapabilitiesVary(t *testing.T) {
	rest := server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/wmts/1.0.0/WMTSCapabilities.xml"}
	for _, tc := range []struct {
		name       string
		input      server.Input
		vary, want string
	}{
		{"WMS", capabilities(owscore.WMS, "1.3.0"), "Accept-Language", "Accept-Language"},
		{"WMTS", capabilities(owscore.WMTS, "1.0.0"), "Accept-Language", "Accept-Language"},
		{"REST", rest, "Accept-Language, Authorization", "Accept-Language, Authorization, Accept"},
		{"wildcard", rest, "*", "*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := makeConfig(t)
			source, err := engine(t, cfg).Handle(t.Context(), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			xml := readPlan(t, source)
			if source.Status != 200 {
				t.Fatal(source.Status, string(xml))
			}
			var body *trackedBody
			cfg.CapabilitiesMode = server.Encoded
			cfg.EncodedCapabilities = func(context.Context, *server.CapabilitiesRequest) (response.Payload, error) {
				body = &trackedBody{Reader: bytes.NewReader(xml)}
				p := response.Stream(source.Headers["Content-Type"], body, int64(len(xml)))
				p.Cache.ETag, p.Vary = `"en"`, tc.vary
				return p, nil
			}
			e := engine(t, cfg)
			for _, status := range []int{200, 304} {
				in := tc.input
				if status == 304 {
					in.IfNoneMatch = `"en"`
				}
				body = nil
				p, err := e.Handle(t.Context(), in)
				if err != nil {
					t.Fatal(err)
				}
				data := readPlan(t, p)
				if p.Status != status || p.Headers["Vary"] != tc.want || body == nil || body.closes != 1 {
					t.Errorf("want %d, Vary %q and one close, got %d %v, body %+v", status, tc.want, p.Status, p.Headers, body)
				}
				if status == 200 && !bytes.Equal(data, xml) || status == 304 && len(data) != 0 {
					t.Errorf("unexpected body for status %d", status)
				}
			}
		})
	}
}

func TestEncodedCapabilitiesValidation(t *testing.T) {
	base := makeConfig(t)
	_, good := call(t, engine(t, base), capabilities(owscore.WMS, "1.3.0"))
	for _, tc := range []struct {
		name  string
		data  []byte
		limit int
		want  int
	}{
		{"valid", good, 0, 200},
		{"wrong root", []byte(`<Capabilities version="1.3.0"/>`), 0, 500},
		{"wrong version", bytes.ReplaceAll(good, []byte(`version="1.3.0"`), []byte(`version="1.1.1"`)), 0, 500},
		{"trailing document", append(bytes.Clone(good), []byte(`<extra/>`)...), 0, 500},
		{"entity", []byte(`<!DOCTYPE x [<!ENTITY secret SYSTEM "file:///private">]><x/>`), 0, 500},
		{"too large", good, 100, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := makeConfig(t)
			config.CapabilitiesMode = server.Encoded
			config.Limits.MaxCapabilitiesBytes = tc.limit
			config.EncodedCapabilities = func(_ context.Context, r *server.CapabilitiesRequest) (response.Payload, error) {
				if r.WMS == nil || r.Version != "1.3.0" {
					t.Error("missing typed capabilities request")
				}
				return response.Bytes("text/xml", tc.data), nil
			}
			status, data := call(t, engine(t, config), capabilities(owscore.WMS, "1.3.0"))
			if status != tc.want {
				t.Fatal(status, string(data))
			}
		})
	}
}
