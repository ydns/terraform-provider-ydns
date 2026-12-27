package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNewClient(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, key string
		valid               bool
	}{
		{"https", "https://dns.example/", "secret", true},
		{"loopback", "http://[::1]:8080", "secret", true},
		{"remote plaintext", "http://dns.example", "secret", false},
		{"no key", "https://dns.example", "", false},
		{"no endpoint", "", "secret", false},
		{"embedded credentials", "https://user:secret@dns.example", "secret", false},
		{"duplicate prefix", "https://dns.example/api/v2", "secret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newClient(tc.endpoint, tc.key)
			if (err == nil) != tc.valid || (err != nil && strings.Contains(err.Error(), "secret")) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRequest(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"missing", 404, `{"code":"record_not_found"}`, errMissing.Error()},
		{"wrong endpoint", 404, "page not found", "unexpected HTTP 404"},
		{"permission denied", 403, `{"code":"access_denied","detail":"secret"}`, "[redacted]"},
		{"field error", 409, `{"code":"conflict","field":"content","reason":"duplicate"}`, "content: duplicate"},
		{"rate limit", 429, `{"code":"rate_limit"}`, "Retry after 60"},
		{"redirect", 302, "", "unexpected HTTP 302"},
		{"malformed", 200, "{", "decode YDNS"},
		{"incomplete", 200, `{"id":"42","name":"www.example.org.","type":"A","content":"192.0.2.1"}`, "incomplete"},
		{"wrong ID", 200, `{"id":"43","name":"www.example.org.","type":"A","content":"192.0.2.1","ttl":0}`, "mismatched"},
		{"legacy ID", 200, `{"id":"42","name":"www.example.org.","type":"A","content":"192.0.2.1","ttl":0}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := newClient("https://dns.example/", "secret")
			if err != nil {
				t.Fatal(err)
			}
			c.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "https://dns.example/api/v2/zones/z/records/42" || req.Header.Get("Authorization") != "Bearer secret" {
					t.Fatal("invalid request")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": {"60"}, "Location": {"https://elsewhere.example"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			rec, err := c.request(t.Context(), "GET", "z", "42", nil)
			if tc.want == "" {
				if err != nil || rec.ID != "42" || rec.TTL != 0 {
					t.Fatalf("unexpected record: %+v %v", rec, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") || errors.Is(err, errMissing) != (tc.name == "missing") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestRefresh(t *testing.T) {
	for _, tc := range []struct{ name, owner, content, wantName, wantContent string }{
		{"normalized", "www.example.org.", `"hello"`, "www", "hello"},
		{"renamed", "new.example.org.", `"hello"`, "new.example.org.", "hello"},
		{"changed", "www.example.org.", `"bye"`, "www", `"bye"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := recordModel{Name: types.StringValue("www"), Type: types.StringValue("txt"), Content: types.StringValue("hello"), FQDN: types.StringValue("www.example.org."), CanonicalContent: types.StringValue(`"hello"`)}
			m.refresh(record{ID: "42", Inactive: true, recordInput: recordInput{Name: tc.owner, Type: "TXT", TTL: 60, Content: tc.content}})
			if m.Name.ValueString() != tc.wantName || m.Content.ValueString() != tc.wantContent || m.Type.ValueString() != "txt" || m.TTL.ValueInt64() != 60 || !m.Inactive.ValueBool() {
				t.Fatalf("unexpected refresh: %+v", m)
			}
		})
	}
}
