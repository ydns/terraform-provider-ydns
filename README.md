# YDNS provider for Terraform and OpenTofu

Manage individual DNS records in existing YDNS primary zones through [API v2](https://ydns.io/api/v2/openapi.json). The provider uses the Terraform Plugin Framework. It has been tested with Terraform 1.5.7 and OpenTofu 1.13.11 against a local API fixture.

## Configure the provider

The provider connects to `https://ydns.io` by default. The [complete example](examples/records/main.tf) passes the API key through a sensitive input variable.

```hcl
variable "ydns_api_key" {
  type        = string
  sensitive   = true
  description = "Regular YDNS API key for the target instance."
}

provider "ydns" {
  api_key = var.ydns_api_key
}
```

Supply `TF_VAR_ydns_api_key` through your secret manager or CI secret store. Terraform and OpenTofu read this environment variable as the value of `var.ydns_api_key`. Keep credentials out of source control and protect saved plans and state.

## Install from source

This repository supplies source code. The example uses a local filesystem mirror and the explicit provider address `registry.terraform.io/ydns/ydns` so both CLIs resolve the same package. It does not require a published registry release.

From the provider directory, use Go 1.27.5 and a POSIX shell on Linux or macOS.

```sh
platform="$(go env GOOS)_$(go env GOARCH)"
package_dir="$PWD/mirror/registry.terraform.io/ydns/ydns/0.1.0/$platform"
mkdir -p "$package_dir"
go build -ldflags="-X main.version=0.1.0" \
  -o "$package_dir/terraform-provider-ydns_v0.1.0" .

cat > local.tfrc <<CONFIG
provider_installation {
  filesystem_mirror {
    path    = "$PWD/mirror"
    include = ["registry.terraform.io/ydns/ydns"]
  }
  direct {
    exclude = ["registry.terraform.io/ydns/ydns"]
  }
}
CONFIG
export TF_CLI_CONFIG_FILE="$PWD/local.tfrc"
```

Keep the mirror available while using the provider. The CLI configuration applies to this shell. If you already use a CLI configuration, merge the installation rules into it. For a changed binary, use a new version in the directory, filename, build flag and module constraint, then run `init -upgrade` to update the lock file.

## Deploy records

Use a regular bearer key belonging to an owner or editor of a primary zone. Legacy Basic Auth keys and DynDNS update tokens cannot manage records. For a custom instance, set `YDNS_ENDPOINT` to its origin before running the commands below.

```sh
: "${TF_VAR_ydns_api_key:?Set TF_VAR_ydns_api_key before continuing}"
curl -fsS -H "Authorization: Bearer $TF_VAR_ydns_api_key" "${YDNS_ENDPOINT:-https://ydns.io}/api/v2/zones"
```

Copy the zone's `id` from the response. The [example](examples/records/main.tf) creates a `www` A record and a `shop` CNAME pointing to it. Replace the documentation address and check both names before applying. Use a disposable zone for a trial run.

```sh
export TF_VAR_zone_id='replace-with-zone-id'
cd examples/records
cli=tofu  # or cli=terraform
"$cli" init
"$cli" validate
"$cli" plan
"$cli" apply
```

Review the proposed changes before confirming. A successful apply means YDNS accepted the change. Publication to nameservers runs asynchronously, and cached answers may persist until their TTL expires. To remove the example records, run `"$cli" destroy` in the same directory.

## Configuration reference

Provider arguments take precedence over environment variables.

| Argument | Environment fallback | Default |
| --- | --- | --- |
| `endpoint` | `YDNS_ENDPOINT` | `https://ydns.io` |
| `api_key` | `YDNS_API_KEY` | Required |

For a custom instance, specify the origin without `/api/v2`. Use HTTPS except for local development on loopback. Redirects are rejected.

To use `YDNS_API_KEY` directly, omit the `ydns_api_key` variable declaration and use `provider "ydns" {}`. The shell commands in this guide use `TF_VAR_ydns_api_key` to match the primary example.

### Resource `ydns_record`

| Argument | Meaning |
| --- | --- |
| `zone_id` | Required string. Changing the zone replaces the resource. |
| `name` | Required string. Relative owner, `@` for the apex, or an absolute name inside the zone. |
| `type` | Required string. Case-insensitive DNS type supported by API v2. |
| `content` | Required string. RDATA up to 4096 bytes. Include priority for MX and SRV. |
| `ttl` | Optional integer from 0 to 2147483647 seconds. Defaults to 300. |

Read-only attributes are `id` (record ID), `fqdn` (absolute owner with trailing dot), `canonical_content` (normalized RDATA) and `inactive` (server-side status). The provider preserves the configured spelling across refreshes and detects changes to canonical values.

```hcl
resource "ydns_record" "mail" {
  zone_id = var.zone_id
  name    = "@"
  type    = "MX"
  content = "10 mail.example.org."
}

resource "ydns_record" "policy" {
  zone_id = var.zone_id
  name    = "_dmarc"
  type    = "TXT"
  content = "v=DMARC1; p=none"
}
```

Use one resource per record. **All records at the same owner and type share a TTL.** YDNS propagates TTL changes to the entire RRset, including records managed outside Terraform. Configure a consistent value to avoid repeated changes. YDNS enforces permissions, reservations, RDATA syntax and record conflicts. Leave secondary zones, reserved DynDNS hosts, managed SOA and apex NS records under server control.

## Import and recovery

List records and use the exact string IDs, including numeric legacy IDs. Define the matching resource in configuration first. Import reads the existing record without modifying it.

```sh
curl -fsS -H "Authorization: Bearer $TF_VAR_ydns_api_key" \
  "${YDNS_ENDPOINT:-https://ydns.io}/api/v2/zones/$TF_VAR_zone_id/records"
"$cli" import ydns_record.www "$TF_VAR_zone_id/RECORD_ID"
"$cli" plan
```

Use the canonical name, type, content and TTL from the API for a clean first plan. Relative names or alternate RDATA spellings can cause a one-time in-place update after import.

An explicit `record_not_found` on refresh causes recreation at the next apply. Permission failures and generic HTTP errors preserve state. After a timeout during creation, check the record list and import any successful creation before retrying. For HTTP 429, wait for the indicated interval before retrying.

## Development

Run from `terraform-provider-ydns/`. The optional CLI suite requires both executables on PATH. It builds a temporary mirror, uses a loopback server and runs with isolated state and dummy credentials.

```sh
go test ./...
go vet ./...
YDNS_TEST_CLI=1 go test -count=1 -run TestCLI ./...
terraform fmt -check -recursive
tofu fmt -check -recursive
```
