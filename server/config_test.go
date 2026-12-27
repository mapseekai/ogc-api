package server_test

import (
	"bytes"
	"encoding/xml"
	"net/url"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/server"
)

func TestAdmissionValidation(t *testing.T) {
	config := makeConfig(t)
	config.MaxConcurrent = -1
	if _, err := server.New(config); err == nil {
		t.Fatal("accepted negative concurrency")
	}
}

func TestRESTBaseReplay(t *testing.T) {
	for _, suffix := range []string{"?", "#", "?v=1", "#id"} {
		cfg := makeConfig(t)
		cfg.RESTBaseURL += "/root" + suffix
		if _, err := server.New(cfg); err == nil {
			t.Errorf("accepted %s", cfg.RESTBaseURL)
		}
	}
	for _, prefix := range []string{"/root", "/root%3F%23"} {
		t.Run(prefix, func(t *testing.T) {
			cfg := makeConfig(t)
			cfg.WMTSURL += "?tenant=one"
			cfg.RESTBaseURL += prefix
			e := engine(t, cfg)
			status, data := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
			var doc struct {
				Resources []struct {
					Template string `xml:"template,attr"`
				} `xml:"Contents>Layer>ResourceURL"`
			}
			if status != 200 || !bytes.Contains(data, []byte("tenant=one")) || xml.Unmarshal(data, &doc) != nil || len(doc.Resources) == 0 {
				t.Fatal(status, string(data))
			}
			for _, resource := range doc.Resources {
				if !strings.Contains(resource.Template, "/tiles/") {
					continue
				}
				link := strings.NewReplacer("{Style}", "default", "{TileMatrixSet}", "local", "{TileMatrix}", "L00", "{TileRow}", "0", "{TileCol}", "0").Replace(resource.Template)
				u, err := url.Parse(link)
				if err != nil {
					t.Fatal(err)
				}
				status, _ = call(t, e, server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: u.EscapedPath(), RawQuery: u.RawQuery})
				if status != 200 || !strings.HasPrefix(u.EscapedPath(), prefix+"/tiles/") {
					t.Fatal(link, status)
				}
				return
			}
			t.Fatal("missing tile template")
		})
	}
}

func TestTrustedURLsAndPrefix(t *testing.T) {
	for _, target := range []string{"/wms", "https://user:password@example.test/wms", "https://example.test/wms?token=secret", "https://example.test/wms?SERVICE=WMS"} {
		t.Run(target, func(t *testing.T) {
			config := makeConfig(t)
			config.WMSURL = target
			if _, err := server.New(config); err == nil {
				t.Fatal("unsafe public URL accepted")
			}

		})
	}
	config, err := demo.Config("https://public.example.test/deploy/prefix")
	if err != nil {
		t.Fatal(err)
	}
	e := engine(t, config)
	status, data := call(t, e, server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/deploy/prefix/tiles/world/default/local/L00/0/0.png"})
	if status != 200 {
		t.Fatal(status, string(data))
	}
	_, data = call(t, e, capabilities(owscore.WMTS, "1.0.0"))
	if !bytes.Contains(data, []byte("https://public.example.test/deploy/prefix/tiles/")) {
		t.Fatal("deployment prefix was lost")
	}
}

func makeConfig(t *testing.T) server.Config {
	t.Helper()
	config, err := demo.Config("https://public.example.test")
	if err != nil {
		t.Fatal(err)
	}
	return config
}
