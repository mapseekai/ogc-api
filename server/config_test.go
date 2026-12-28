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

func TestPublishedWMSQuery(t *testing.T) {
	for _, tc := range []struct{ suffix, separator, tenant string }{
		{"", "?", ""},
		{"%23", "?", ""},
		{"&", "?", ""},
		{"?", "", ""},
		{"?tenant=az", "&", "az"},
		{"?tenant=az&", "", "az"},
		{"?tenant=a?", "&", "a?"},
		{"?tenant=a%26", "&", "a&"},
	} {
		cfg := makeConfig(t)
		cfg.WMSURL += tc.suffix
		e := engine(t, cfg)
		for _, version := range []string{"1.0.0", "1.1.0", "1.1.1", "1.3.0"} {
			t.Run(version+"/"+tc.suffix, func(t *testing.T) {
				status, data := call(t, e, capabilities(owscore.WMS, version))
				var doc struct {
					Map struct {
						URL string `xml:"onlineResource,attr"`
					} `xml:"Capability>Request>Map>DCPType>HTTP>Get"`
					GetMap struct {
						URL string `xml:"href,attr"`
					} `xml:"Capability>Request>GetMap>DCPType>HTTP>Get>OnlineResource"`
				}
				if err := xml.Unmarshal(data, &doc); err != nil || status != 200 {
					t.Fatalf("status=%d err=%v", status, err)
				}
				raw := doc.GetMap.URL
				if version == "1.0.0" {
					raw = doc.Map.URL
				}
				if want := cfg.WMSURL + tc.separator; raw != want {
					t.Errorf("operation URL = %q, want %q", raw, want)
				}
				u, err := url.Parse(raw + "SERVICE=WMS&REQUEST=GetMap")
				if err != nil {
					t.Fatal(err)
				}
				q := u.Query()
				if q.Get("REQUEST") != "GetMap" || q.Get("SERVICE") != "WMS" || q.Get("tenant") != tc.tenant {
					t.Errorf("unexpected parameters in %q: %v", u, q)
				}
			})
		}
	}
}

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
	for _, target := range []string{"/wms", "https://user:password@example.test/wms", "https://example.test/wms?token=secret", "https://example.test/wms?SERVICE=WMS", "https://example.test/wms#", "https://example.test/wms#part"} {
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
	config.RESTTemplates[1].Fixed["FORMAT"] = "unknown"
	config.RESTTemplates[1].Pattern = "/changed"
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
