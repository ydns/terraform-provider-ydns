# YDNS provider for Terraform and OpenTofu

Manage individual DNS records in existing [YDNS](https://ydns.io) primary zones through [API v2](https://ydns.io/api/v2/openapi.json). Create, update, import and delete records, review changes in a plan and correct drift from the YDNS dashboard.

[Quick start](#quick-start) · [Authentication](#authentication-and-endpoints) · [Record reference](#ydns_record) · [Examples](#record-examples) · [Import](#import-existing-records) · [Troubleshooting](#troubleshooting) · [Local installation](#install-from-source)

## Quick start

You need Terraform or OpenTofu, an existing primary zone and a regular YDNS API key for an owner or editor of that zone. A legacy Basic Auth key or a DynDNS update URL cannot manage zone records.

### 1. Configure the provider

Create `main.tf` in an empty directory or start with the [complete example](examples/records/main.tf). The short source address lets each CLI use its own registry. Registry installation requires the release to be listed there. Before the first listing, follow [Install from source](#install-from-source) first.

```hcl
terraform {
  required_providers {
    ydns = {
      source  = "ydns/ydns"
      version = "~> 0.1.0"
    }
  }
}

variable "ydns_api_key" {
  type      = string
  sensitive = true
}

provider "ydns" {
  api_key = var.ydns_api_key
}
```

The endpoint defaults to `https://ydns.io`. Supply `TF_VAR_ydns_api_key` from a secret manager or CI secret store. For an interactive Bash session you can enter the key without putting it into shell history.

```bash
read -rsp 'YDNS API key: ' TF_VAR_ydns_api_key
echo
export TF_VAR_ydns_api_key
```

### 2. Find the zone ID

Check the target instance before sending credentials. If you use another instance, set `YDNS_ENDPOINT` to the origin that issued the key. Run the following in the same shell.

```sh
curl -fsS -H "Authorization: Bearer $TF_VAR_ydns_api_key" \
  "${YDNS_ENDPOINT:-https://ydns.io}/api/v2/zones"
```

Copy the `id` of the intended primary zone. Keep IDs as strings, including older numeric identifiers.

```sh
export TF_VAR_zone_id='replace-with-zone-id'
```

### 3. Declare a record

Append the following to `main.tf`. Replace the documentation address with your server's public address. If `www` already exists, [import it](#import-existing-records) before applying.

```hcl
variable "zone_id" {
  type = string
}

resource "ydns_record" "www" {
  zone_id = var.zone_id
  name    = "www"
  type    = "A"
  ttl     = 300
  content = "192.0.2.10"
}

output "www_fqdn" {
  value = ydns_record.www.fqdn
}
```

### 4. Review and apply

Choose one CLI for the working directory. The examples below use `"$cli"` for both. The [example directory](examples/records/main.tf) also creates a `shop` alias, so expect two records if you use it.

```sh
cli=terraform  # or cli=tofu
"$cli" init
"$cli" validate
"$cli" plan
"$cli" apply
```

Confirm the proposed changes only after checking the zone, record names and values. Commit `.terraform.lock.hcl` to your infrastructure repository. Protect state and saved plans because they can contain sensitive data. The `sensitive` flag redacts normal CLI output.

After applying, run `"$cli" plan` again to confirm there are no pending changes. YDNS queues publication to its nameservers asynchronously. A successful apply confirms that the API accepted the record. Check authoritative DNS separately and allow time for cached answers to expire.

```sh
dig @ns1.example.org www.example.org. A +short
```

Replace the nameserver and owner above with your zone's actual values.

## Authentication and endpoints

| Provider argument | Environment fallback | If omitted from both |
| --- | --- | --- |
| `api_key` | `YDNS_API_KEY` | Configuration fails |
| `endpoint` | `YDNS_ENDPOINT` | `https://ydns.io` |

Explicit provider arguments take precedence. Both values must be known during planning. The primary example uses `TF_VAR_ydns_api_key` to supply a Terraform variable. To let the provider read `YDNS_API_KEY` directly, remove the input variable declaration and use this block instead.

```hcl
provider "ydns" {}
```

In that case, also substitute `$YDNS_API_KEY` for `$TF_VAR_ydns_api_key` in the curl examples. To rotate a key, replace the secret in the same location and verify access with a plan before revoking the old key.

For a custom instance, use an HTTPS origin without a path, credentials or the `/api/v2` suffix. Redirects are rejected. Plain HTTP is allowed on loopback for local development.

```hcl
provider "ydns" {
  endpoint = "https://dns.example.org"
  api_key  = var.ydns_api_key
}
```

Keep separate state for separate instances. Switching the endpoint of an existing configuration can make records appear missing.

## `ydns_record`

One resource represents one DNS record. The provider manages records within a zone you already control. YDNS enforces account permissions, reservations and DNS syntax. Leave secondary zones, reserved DynDNS hosts, managed SOA records and apex nameservers under server control.

| Argument | Type | Description |
| --- | --- | --- |
| `zone_id` | string, required | ID of the primary zone. Changing this replaces the record. |
| `name` | string, required | Relative owner such as `www`, `@` for the apex or an absolute name such as `www.example.org.` inside the zone. |
| `type` | string, required | Case-insensitive DNS record type. |
| `content` | string, required | Record data (RDATA), 1 to 4096 bytes. Include any priority, weight and port in this value. |
| `ttl` | integer, optional | Cache lifetime in seconds from 0 to 2147483647. Defaults to 300. |

Supported types are `A`, `AAAA`, `AFSDB`, `CAA`, `CNAME`, `DNAME`, `DNSKEY`, `DS`, `HINFO`, `LOC`, `MX`, `NAPTR`, `NS`, `PTR`, `RP`, `SPF`, `SRV`, `SSHFP`, `TLSA` and `TXT`.

**Use the same TTL for every record with the same name and type.** These records form an RRset. Changing the TTL of one member updates the entire RRset in YDNS, including members managed outside Terraform.

| Read-only attribute | Meaning |
| --- | --- |
| `id` | Record ID used by API v2 and imports. |
| `fqdn` | Canonical absolute owner name with a trailing dot. |
| `canonical_content` | RDATA after server normalization, such as a compressed IPv6 address or quoted TXT value. |
| `inactive` | Whether YDNS marks the record inactive. Check the dashboard if this is unexpected. |

The provider retains the configured spelling while the canonical values stay unchanged. For example, `www` and the absolute owner returned by YDNS do not produce a recurring diff. Changes to name, type, content or TTL update the record in place.

## Record examples

### Alias and IPv6

Reference the computed name of the A record from the quick start. This also establishes the dependency between the two resources. Use a separate owner for a CNAME because it cannot coexist with other data at the same name.

```hcl
resource "ydns_record" "shop" {
  zone_id = var.zone_id
  name    = "shop"
  type    = "CNAME"
  content = ydns_record.www.fqdn
}

resource "ydns_record" "www_ipv6" {
  zone_id = var.zone_id
  name    = "www"
  type    = "AAAA"
  content = "2001:db8::10"
}
```

### Mail, text and service discovery

MX uses priority followed by a hostname. SRV uses priority, weight, port and target. Use absolute target names and replace the example values with your own.

```hcl
resource "ydns_record" "mail" {
  zone_id = var.zone_id
  name    = "@"
  type    = "MX"
  content = "10 mail.example.org."
}

resource "ydns_record" "dmarc" {
  zone_id = var.zone_id
  name    = "_dmarc"
  type    = "TXT"
  content = "v=DMARC1; p=none"
}

resource "ydns_record" "sip" {
  zone_id = var.zone_id
  name    = "_sip._tcp"
  type    = "SRV"
  content = "10 5 5060 sip.example.org."
}
```

### Multiple addresses

Use stable keys so changing an address updates the corresponding record without changing its Terraform address.

```hcl
resource "ydns_record" "edge" {
  for_each = {
    east = "192.0.2.20"
    west = "192.0.2.21"
  }

  zone_id = var.zone_id
  name    = "edge"
  type    = "A"
  content = each.value
  ttl     = 60
}
```

## Import existing records

Declare the matching resource first and run `"$cli" init`. List the records, then use the exact `zone_id/record_id` pair. Each record should belong to only one resource in one state.

```sh
curl -fsS -H "Authorization: Bearer $TF_VAR_ydns_api_key" \
  "${YDNS_ENDPOINT:-https://ydns.io}/api/v2/zones/$TF_VAR_zone_id/records"
"$cli" import ydns_record.www "$TF_VAR_zone_id/RECORD_ID"
"$cli" plan
```

Replace `RECORD_ID` with the record's `id`. For a resource with `for_each`, quote the address, for example `'ydns_record.edge["east"]'`. Import reads the existing record into state. Match its canonical name, type, content and current TTL to avoid a one-time update. Omitting a non-default TTL can change the whole RRset on the next apply.

## Updates, deletion and upgrades

- **Update** the desired fields and review the plan. External edits appear during refresh. Applying generally restores the configured values.
- **Delete** a record by removing its resource block and applying the reviewed plan. Remove dependent references first. `destroy` affects the entire working state.
- **Stop managing a record** while preserving it in DNS by removing its configuration and running `"$cli" state rm ydns_record.www` before the next plan. Back up state first and check that the plan proposes neither deletion nor recreation.
- **Upgrade** by reviewing the [releases](https://github.com/ydns/terraform-provider-ydns/releases), adjusting the version constraint if necessary, running `"$cli" init -upgrade` and reviewing the lock file and plan. The quick start accepts patch releases in the 0.1 series.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Provider unavailable during init | Check the registry, version constraint, platform and CLI mirror configuration. Before publication use the local installation below. |
| Missing variable `ydns_api_key` | The quick start expects `TF_VAR_ydns_api_key`. The provider-only fallback uses `YDNS_API_KEY` with an empty provider block. |
| HTTP 400 | Check the reported field, record type, owner, TTL and RDATA. |
| HTTP 401 or 403 | Verify the endpoint, key validity, zone role and whether the record is reserved or protected. |
| HTTP 409 | Check for a duplicate record, reserved owner or conflicting CNAME. Import an existing record you intend to manage. |
| HTTP 429 | Wait for the indicated retry interval and reduce request volume. |
| Timeout while creating | List records before retrying. If creation succeeded, import the record to avoid a duplicate. |
| Repeated TTL changes | Give all members of the RRset the same TTL and check for other writers. |
| Missing record on refresh | API error `record_not_found` removes the record from state. A subsequent plan proposes recreation if the resource is still configured. A generic HTTP 404 is an error. |

## Install from source

Use Go 1.27.5, a POSIX shell and a clean copy of this repository on Linux or macOS. Run these commands from the provider directory. This builds a local development package for the current host and configures both registry addresses.

```sh
platform="$(go env GOOS)_$(go env GOARCH)"
mirror="$PWD/mirror"
for registry in registry.terraform.io registry.opentofu.org; do
  package_dir="$mirror/$registry/ydns/ydns/0.1.0/$platform"
  mkdir -p "$package_dir"
  go build -ldflags="-X main.version=0.1.0" \
    -o "$package_dir/terraform-provider-ydns_v0.1.0" .
done

cat > local.tfrc <<CONFIG
provider_installation {
  filesystem_mirror {
    path    = "$mirror"
    include = ["registry.terraform.io/ydns/ydns", "registry.opentofu.org/ydns/ydns"]
  }
  direct {
    exclude = ["registry.terraform.io/ydns/ydns", "registry.opentofu.org/ydns/ydns"]
  }
}
CONFIG
export TF_CLI_CONFIG_FILE="$PWD/local.tfrc"
cd examples/records
```

Continue with the credentials and zone ID from the quick start. Keep the mirror available for this shell. Use a separate working directory and lock file for local builds because their checksums can differ from signed releases. Restore your previous CLI configuration before installing from a registry.

## Development and releases

Run `go test ./...` and `go vet ./...`. With Terraform and OpenTofu on `PATH`, run `YDNS_TEST_CLI=1 go test -count=1 ./...` to exercise both CLIs against a loopback API fixture. No production credentials are required.

See the [release guide](RELEASING.md) and [changelog](CHANGELOG.md). Distributed under the [MIT License](LICENSE).
