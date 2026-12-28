package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func TestZoneResolution(t *testing.T) {
	const zones = `[{"name":"example.org","id":"parent","mode":"primary","role":"editor","status":"ok","dnssec":false,"public":false,"audit_enabled":true},{"name":"xn--bcher-kva.example.org","id":"child","mode":"primary","role":"owner","status":"ok","dnssec":true,"public":false,"audit_enabled":true}]`
	for _, tc := range []struct{ name, input, want string }{
		{"exact delegated zone", "example.org", "parent"},
		{"Unicode and root dot", "BÜCHER.Example.org.", "child"},
		{"no suffix matching", "missing.example.org", ""},
		{"IP address", "192.0.2.1", ""},
		{"empty label", "foo..org", ""},
		{"legacy ID", "123", "123"},
		{"invalid ID", "a/b", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := zoneTestClient(t, func(req *http.Request) (int, string) {
				if req.URL.Path != "/api/v2/zones" || req.Method != "GET" || tc.input == "123" {
					t.Fatalf("unexpected lookup %s", req.URL)
				}
				return 200, zones
			})
			got, err := c.resolveZoneID(t.Context(), tc.input)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func zoneTestClient(t *testing.T, reply func(*http.Request) (int, string)) *client {
	t.Helper()
	c, err := newClient("https://dns.example", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		code, body := reply(req)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return c
}

func TestZoneReadFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"lost access", 403, `{"code":"access_denied"}`},
		{"generic not found", 404, `{"code":"not_found"}`},
		{"wrong problem type", 404, `{"code":"record_not_found"}`},
		{"missing boolean", 200, `{"id":"z","name":"example.org","mode":"primary","role":"owner","status":"ok","dnssec":false,"public":false}`},
		{"wrong ID", 200, `{"id":"other","name":"example.org","mode":"primary","role":"owner","status":"ok","dnssec":false,"public":false,"audit_enabled":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := zoneTestClient(t, func(*http.Request) (int, string) { return tc.status, tc.body })
			_, err := c.zoneRequest(t.Context(), http.MethodGet, "z", nil)
			if err == nil || errors.Is(err, errMissing) {
				t.Fatalf("expected a read error, got %v", err)
			}
		})
	}
}

func TestZoneReadOnlySettings(t *testing.T) {
	var resp resource.SchemaResponse
	(&zoneResource{}).Schema(t.Context(), resource.SchemaRequest{}, &resp)
	for _, name := range []string{"dnssec", "audit_enabled", "public"} {
		t.Run(name, func(t *testing.T) {
			attr := resp.Schema.Attributes[name]
			if attr == nil || !attr.IsComputed() || attr.IsOptional() || attr.IsRequired() {
				t.Fatalf("%s must be read-only", name)
			}
		})
	}
}
