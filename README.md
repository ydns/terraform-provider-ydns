# YDNS provider for Terraform and OpenTofu

Manage [YDNS](https://ydns.io) zones and DNS records through [API v2](https://ydns.io/api/v2/openapi.json). Create, import and delete zones, manage their DNS records and review planned changes before applying them.

[Quick start](#quick-start) · [Authentication](#authentication-and-endpoints) · [Zones](#ydns_zone) · [Existing zones](#use-an-existing-zone) · [Record reference](#ydns_record) · [Examples](#record-examples) · [Import](#import-existing-records) · [Troubleshooting](#troubleshooting) · [Local installation](#install-from-source)

## Quick start

You need Terraform or OpenTofu, a regular YDNS API key and a domain you control. A legacy Basic Auth key or a DynDNS update URL cannot manage zone records.

### 1. Configure the provider

Create `main.tf` in an empty directory or start with the [complete example](examples/records/main.tf). The short source address lets each CLI use its own registry. Registry installation requires the release to be listed there. Until version 0.2.0 is listed, follow [Install from source](#install-from-source) first.

```hcl
terraform {
  required_providers {
    ydns = {
      source  = "ydns/ydns"
      version = "~> 0.2.0"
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

### 2. Declare the zone

Append this block to `main.tf` and replace `example.org` with your own domain. The account must own any ancestor zones already hosted by YDNS. Configure delegation at your registrar separately.

```hcl
resource "ydns_zone" "example" {
  name = "example.org"
}
```

If the zone already exists, [look it up by name](#use-an-existing-zone) to manage only its records, or [import it](#import-existing-records) to manage the zone as well. Creating a duplicate fails.

### 3. Add a record

Append the following block and replace the example IP. The reference `ydns_zone.example.id` supplies the ID automatically. Both CLIs create the zone before its records and destroy managed records before the zone. No explicit `depends_on` is needed.

```hcl
resource "ydns_record" "www" {
  zone_id = ydns_zone.example.id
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

Choose one CLI for the working directory. The examples below use `"$cli"` for both. The [example directory](examples/records/main.tf) also creates a `shop` alias, so expect one zone and two records if you use it. **Destroying the zone deletes its contents, including unmanaged records.**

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

## `ydns_zone`

### Settings and lifecycle

| Argument | Meaning |
| --- | --- |
| `name` | Required domain name, including IDNA input. New zones allow up to 63 ASCII characters after conversion. Changing the domain replaces the zone. |
| `mode` | `primary` (default) or `secondary`. Changing the mode replaces the zone. |
| `primaries` | Set of one to eight public primary server IP addresses, required only for secondary zones. Changes replace the zone. |

The read-only `id` connects the zone to records. The read-only `status` reports the latest YDNS zone check (`ok`, `warning` or `error`). A new zone can show `warning` while publication and delegation are pending.

The provider reports `dnssec`, `audit_enabled` and `public` as **read-only** attributes. Manage these settings in YDNS. Terraform and OpenTofu reject them as configuration arguments and preserve external changes.

**Deleting or replacing a zone also deletes all records, host reservations and delegates, including objects outside this state.** Review replacement plans carefully. For important zones, consider adding `lifecycle { prevent_destroy = true }` to the resource. This guard only applies while the block remains in configuration.

### Secondary zones

```hcl
resource "ydns_zone" "secondary" {
  name      = "secondary.example.org"
  mode      = "secondary"
  primaries = ["192.0.2.53"]
}
```

Replace the example address with your public primary nameserver address. Verify ownership in the YDNS web interface to enable transfers. Secondary records come from the external primary and are read-only. API v2 omits the primary server list from reads, so the provider retains the configured addresses in state and cannot detect external address changes or import secondary zones.

## Use an existing zone

Use the data source to manage records without managing the zone itself. It looks up an exact domain name in the zones visible to your key, including delegated zones. Case, a trailing dot and equivalent IDNA spellings are accepted. A missing match fails the plan.

```hcl
data "ydns_zone" "existing" {
  name = "example.org"
}

resource "ydns_record" "api" {
  zone_id = data.ydns_zone.existing.id
  name    = "api"
  type    = "A"
  content = "192.0.2.20"
}
```

The required input is `name`. The outputs are `id`, `mode` and `role`. An owner or editor can write records in a primary zone. Destroying the example removes the managed record and leaves the existing zone intact.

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
  zone_id = ydns_zone.example.id
  name    = "shop"
  type    = "CNAME"
  content = ydns_record.www.fqdn
}

resource "ydns_record" "www_ipv6" {
  zone_id = ydns_zone.example.id
  name    = "www"
  type    = "AAAA"
  content = "2001:db8::10"
}
```

### Mail, text and service discovery

MX uses priority followed by a hostname. SRV uses priority, weight, port and target. Use absolute target names and replace the example values with your own.

```hcl
resource "ydns_record" "mail" {
  zone_id = ydns_zone.example.id
  name    = "@"
  type    = "MX"
  content = "10 mail.example.org."
}

resource "ydns_record" "dmarc" {
  zone_id = ydns_zone.example.id
  name    = "_dmarc"
  type    = "TXT"
  content = "v=DMARC1; p=none"
}

resource "ydns_record" "sip" {
  zone_id = ydns_zone.example.id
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

  zone_id = ydns_zone.example.id
  name    = "edge"
  type    = "A"
  content = each.value
  ttl     = 60
}
```

## Import existing records

Declare the matching resources and run `"$cli" init`. To take ownership of an existing primary zone in Terraform state, import by domain name or zone ID. The API key must belong to the zone owner.

```sh
"$cli" import ydns_zone.example example.org
"$cli" plan
```

Importing a zone does not automatically add its records to state. To adopt a record, use the domain name and record ID. The original `ZONE_ID/RECORD_ID` syntax is also supported. If necessary, list the records using the imported resource's ID from the CLI console.

```sh
zone_id=$(echo 'ydns_zone.example.id' | "$cli" console | tr -d '"')
curl -fsS -H "Authorization: Bearer $TF_VAR_ydns_api_key" \
  "${YDNS_ENDPOINT:-https://ydns.io}/api/v2/zones/$zone_id/records"
"$cli" import ydns_record.www example.org/RECORD_ID
"$cli" plan
```

Replace `RECORD_ID` with the record's `id`. For a resource with `for_each`, quote the address, for example `'ydns_record.edge["east"]'`. Import reads the existing record into state. Match its canonical name, type, content and current TTL to avoid a one-time update. Omitting a non-default TTL can change the whole RRset on the next apply.

## Updates, deletion and upgrades

- **Update** the desired fields and review the plan. External edits appear during refresh. Applying generally restores the configured values.
- **Delete** a record by removing its resource block and applying the reviewed plan. Remove dependent references first. `destroy` affects the entire working state.
- **Stop managing a record** while preserving it in DNS by removing its configuration and running `"$cli" state rm ydns_record.www` before the next plan. Back up state first and check that the plan proposes neither deletion nor recreation.
- **Upgrade** by reviewing the [releases](https://github.com/ydns/terraform-provider-ydns/releases), adjusting the version constraint if necessary, running `"$cli" init -upgrade` and reviewing the lock file and plan. The quick start accepts patch releases in the 0.2 series.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Provider unavailable during init | Check the registry, version constraint, platform and CLI mirror configuration. Before publication use the local installation below. |
| Missing variable `ydns_api_key` | The quick start expects `TF_VAR_ydns_api_key`. The provider-only fallback uses `YDNS_API_KEY` with an empty provider block. |
| HTTP 400 | Check the reported field, record type, owner, TTL and RDATA. |
| HTTP 401 or 403 | Verify the endpoint, key validity, zone role and whether the record is reserved or protected. |
| HTTP 409 | Check for a duplicate record, reserved owner or conflicting CNAME. Import an existing record you intend to manage. |
| HTTP 429 | Wait for the indicated retry interval and reduce request volume. |
| Zone read returns 403 | YDNS can return this for both a missing zone and a permission loss. The provider preserves state. Check access and confirm deletion independently before removing stale state. |
| Timeout while creating a record | List records before retrying. If creation succeeded, import the record to avoid a duplicate. |
| Repeated TTL changes | Give all members of the RRset the same TTL and check for other writers. |
| Missing record on refresh | API error `record_not_found` removes the record from state. A subsequent plan proposes recreation if the resource is still configured. A generic HTTP 404 is an error. |

## Install from source

Use Go 1.27.5, a POSIX shell and a clean copy of this repository on Linux or macOS. Run these commands from the provider directory. This builds a local development package for the current host and configures both registry addresses.

```sh
platform="$(go env GOOS)_$(go env GOARCH)"
mirror="$PWD/mirror"
for registry in registry.terraform.io registry.opentofu.org; do
  package_dir="$mirror/$registry/ydns/ydns/0.2.0/$platform"
  mkdir -p "$package_dir"
  go build -ldflags="-X main.version=0.2.0" \
    -o "$package_dir/terraform-provider-ydns_v0.2.0" .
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

Use the credentials from the quick start and replace the domain and address in the example. Keep the mirror available for this shell. Use a separate working directory and lock file for local builds because their checksums can differ from signed releases. Restore your previous CLI configuration before installing from a registry.

## Development and releases

Run `go test ./...` and `go vet ./...`. With Terraform and OpenTofu on `PATH`, run `YDNS_TEST_CLI=1 go test -count=1 ./...` to exercise both CLIs against a loopback API fixture. No production credentials are required.

See the [release guide](RELEASING.md) and [changelog](CHANGELOG.md). Distributed under the [MIT License](LICENSE).
