package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Exercise the actual plugin handshake and Terraform state transitions offline.
func TestCLI(t *testing.T) {
	if os.Getenv("YDNS_TEST_CLI") == "" {
		t.Skip("set YDNS_TEST_CLI=1 to run CLI tests")
	}
	root := t.TempDir()
	mirror := filepath.Join(root, "mirror")
	binary := filepath.Join(mirror, address, "0.2.0", runtime.GOOS+"_"+runtime.GOARCH, "terraform-provider-ydns_v0.2.0")
	if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	config := filepath.Join(root, "cli.tfrc")
	if err := os.WriteFile(config, []byte(fmt.Sprintf("provider_installation {\n filesystem_mirror { path = %q }\n}\n", mirror)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cli := range []string{"terraform", "tofu"} {
		t.Run(cli, func(t *testing.T) {
			dir := t.TempDir()
			var mu sync.Mutex
			var current record
			var managed zone
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("wrong credentials")
					w.WriteHeader(401)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/v2/zones" || r.URL.Path == "/api/v2/zones/z" {
					handleTestZone(t, w, r, &managed, current.ID != "")
					return
				}
				if managed.ID != "z" || managed.Mode != "primary" {
					t.Error("record request without writable zone")
					w.WriteHeader(403)
					return
				}
				target := "/api/v2/zones/z/records"
				if r.Method != "POST" {
					target += "/42"
				}
				if r.URL.Path != target {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(403)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case "POST", "PUT":
					if (r.Method == "POST") != (current.ID == "") || r.Header.Get("Content-Type") != "application/json" {
						w.WriteHeader(409)
						return
					}
					var input recordInput
					dec := json.NewDecoder(r.Body)
					dec.DisallowUnknownFields()
					if err := dec.Decode(&input); err != nil || input.Name != "www" || input.Type != "txt" || input.TTL != 300 {
						t.Errorf("input: %+v %v", input, err)
						w.WriteHeader(400)
						return
					}
					current = record{ID: "42", recordInput: recordInput{Name: "www.example.org.", Type: "TXT", TTL: input.TTL, Content: fmt.Sprintf("%q", input.Content)}}
					if r.Method == "POST" {
						w.WriteHeader(201)
					}
				case "GET":
					if current.ID == "" {
						w.WriteHeader(404)
						if err := json.NewEncoder(w).Encode(map[string]string{"code": "record_not_found"}); err != nil {
							t.Error(err)
						}
						return
					}
				case "DELETE":
					current = record{}
					w.WriteHeader(204)
					return
				default:
					w.WriteHeader(405)
					return
				}
				if err := json.NewEncoder(w).Encode(current); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			run := func(ctx context.Context, want int, args ...string) {
				t.Helper()
				cmd := exec.CommandContext(ctx, cli, args...)
				cmd.Dir = dir
				cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "TF_CLI_CONFIG_FILE=" + config, "CHECKPOINT_DISABLE=1", "YDNS_ENDPOINT=" + server.URL, "YDNS_API_KEY=test-key"}
				output, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
					t.Fatalf("%s %v: %v\n%s", cli, args, err, output)
				}
			}
			ctx := t.Context()
			zoneConfig := `resource "ydns_zone" "test" {
 name = "example.org"
}`
			writeConfig := func(content string) {
				hcl := fmt.Sprintf(`terraform {
 required_providers {
  ydns = { source = %q, version = "0.2.0" }
 }
}
%s
resource "ydns_record" "test" {
 zone_id = ydns_zone.test.id
 name = "www"
 type = "txt"
 content = %q
}
`, address, zoneConfig, content)
				if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(hcl), 0600); err != nil {
					t.Fatal(err)
				}
			}
			writeConfig("first")
			run(ctx, 0, "init", "-input=false")
			writeConfig("")
			run(ctx, 1, "validate")
			initialZone := zoneConfig
			for _, invalid := range []string{
				`name = "bad"`,
				`name = "example.org"
 dnssec = true`,
				`name = "example.org"
 audit_enabled = false`,
				`name = "example.org"
 public = false`,
				`name = "example.org"
 mode = "secondary"`,
				`name = "example.org"
 primaries = ["192.0.2.1"]`,
				`name = "example.org"
 mode = "secondary"
 primaries = ["127.0.0.1"]`,
			} {
				zoneConfig = `resource "ydns_zone" "test" {
` + invalid + `
}`
				writeConfig("first")
				run(ctx, 1, "validate")
			}
			zoneConfig = initialZone
			writeConfig("first")
			run(ctx, 0, "apply", "-auto-approve")
			run(ctx, 0, "plan", "-detailed-exitcode")
			mu.Lock()
			// A dashboard change to read-only flags must not trigger a write.
			*managed.DNSSEC = true
			*managed.AuditEnabled = false
			*managed.Public = true
			mu.Unlock()
			run(ctx, 0, "plan", "-detailed-exitcode")
			writeConfig("second")
			run(ctx, 0, "apply", "-auto-approve")
			mu.Lock()
			got := current.Content
			current.Content = "drift"
			mu.Unlock()
			if got != `"second"` {
				t.Fatalf("update returned %s", got)
			}
			run(ctx, 2, "plan", "-detailed-exitcode")
			run(ctx, 0, "apply", "-auto-approve")
			run(ctx, 0, "state", "rm", "ydns_zone.test")
			run(ctx, 0, "import", "ydns_zone.test", "example.org")
			run(ctx, 0, "plan", "-detailed-exitcode")
			run(ctx, 0, "state", "rm", "ydns_record.test")
			run(ctx, 1, "import", "ydns_record.test", "z/../42")
			run(ctx, 0, "import", "ydns_record.test", "z/42")
			run(ctx, 0, "state", "rm", "ydns_record.test")
			run(ctx, 0, "import", "ydns_record.test", "example.org/42")
			zoneConfig = strings.Replace(zoneConfig, "example.org", "EXAMPLE.ORG.", 1)
			writeConfig("second")
			run(ctx, 0, "apply", "-auto-approve")
			run(ctx, 0, "plan", "-detailed-exitcode")
			state, err := os.ReadFile(filepath.Join(dir, "terraform.tfstate"))
			if err != nil || strings.Contains(string(state), "test-key") {
				t.Fatal("state missing or contains credentials")
			}
			mu.Lock()
			current = record{}
			mu.Unlock()
			run(ctx, 2, "plan", "-detailed-exitcode")
			run(ctx, 0, "apply", "-auto-approve")
			if err := os.WriteFile(filepath.Join(dir, "lookup.tf"), []byte(`data "ydns_zone" "existing" {
 name = "EXAMPLE.ORG."
}
output "existing_zone" { value = data.ydns_zone.existing.id }
`), 0600); err != nil {
				t.Fatal(err)
			}
			run(ctx, 0, "apply", "-auto-approve")
			run(ctx, 0, "plan", "-detailed-exitcode")
			if err := os.Remove(filepath.Join(dir, "lookup.tf")); err != nil {
				t.Fatal(err)
			}
			run(ctx, 0, "destroy", "-auto-approve")
			zoneConfig = `resource "ydns_zone" "test" {
 name = "example.org"
 mode = "secondary"
 primaries = ["192.0.2.1"]
}`
			if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(fmt.Sprintf(`terraform {
 required_providers {
  ydns = { source = %q, version = "0.2.0" }
 }
}
%s
`, address, zoneConfig)), 0600); err != nil {
				t.Fatal(err)
			}
			run(ctx, 0, "apply", "-auto-approve")
			run(ctx, 0, "plan", "-detailed-exitcode")
			run(ctx, 0, "destroy", "-auto-approve")
			mu.Lock()
			defer mu.Unlock()
			if current.ID != "" || managed.ID != "" {
				t.Fatal("record still present")
			}
		})
	}
}

// Called under the same lock as record requests so order is observable.
func handleTestZone(t *testing.T, w http.ResponseWriter, r *http.Request, z *zone, hasRecord bool) {
	t.Helper()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v2/zones":
		var input zoneCreate
		if err := decoder.Decode(&input); err != nil || z.ID != "" || input.Name != "example.org" || (input.Mode == "secondary") != (len(input.Primaries) == 1) {
			t.Errorf("invalid create: %+v %v", input, err)
			w.WriteHeader(400)
			return
		}
		*z = zone{ID: "z", Name: input.Name, Mode: input.Mode, Role: "owner", Status: "warning", DNSSEC: new(false), AuditEnabled: new(true), Public: new(false)}
		w.WriteHeader(201)
	case "GET /api/v2/zones":
		if err := json.NewEncoder(w).Encode([]zone{*z}); err != nil {
			t.Error(err)
		}
		return
	case "GET /api/v2/zones/z":
	case "DELETE /api/v2/zones/z":
		if hasRecord {
			t.Error("zone deleted before record")
		}
		*z = zone{}
		w.WriteHeader(204)
		return
	default:
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(405)
		return
	}
	if err := json.NewEncoder(w).Encode(z); err != nil {
		t.Error(err)
	}
}
