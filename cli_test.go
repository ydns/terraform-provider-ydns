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
	binary := filepath.Join(mirror, address, "0.1.0", runtime.GOOS+"_"+runtime.GOARCH, "terraform-provider-ydns_v0.1.0")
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
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				target := "/api/v2/zones/z/records"
				if r.Method != "POST" {
					target += "/42"
				}
				if r.URL.Path != target || r.Header.Get("Authorization") != "Bearer test-key" {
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
			writeConfig := func(content string) {
				hcl := fmt.Sprintf(`terraform {
 required_providers {
  ydns = { source = %q, version = "0.1.0" }
 }
}
resource "ydns_record" "test" {
 zone_id = "z"
 name = "www"
 type = "txt"
 content = %q
}
`, address, content)
				if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(hcl), 0600); err != nil {
					t.Fatal(err)
				}
			}
			writeConfig("first")
			run(ctx, 0, "init", "-input=false")
			writeConfig("")
			run(ctx, 1, "validate")
			writeConfig("first")
			run(ctx, 0, "apply", "-auto-approve")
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
			run(ctx, 0, "state", "rm", "ydns_record.test")
			run(ctx, 1, "import", "ydns_record.test", "z/../42")
			run(ctx, 0, "import", "ydns_record.test", "z/42")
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
			run(ctx, 0, "destroy", "-auto-approve")
			mu.Lock()
			defer mu.Unlock()
			if current.ID != "" {
				t.Fatal("record still present")
			}
		})
	}
}
