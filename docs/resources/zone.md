---
page_title: "ydns_zone Resource - YDNS"
description: |-
  Manage a primary or secondary YDNS zone.
---

# ydns_zone (Resource)

## Example usage

```hcl
resource "ydns_zone" "example" {
  name = "example.org"
}

resource "ydns_record" "www" {
  zone_id = ydns_zone.example.id
  name    = "www"
  type    = "A"
  content = "192.0.2.10"
}
```

## Settings and lifecycle

| Argument | Meaning |
| --- | --- |
| `name` | Required domain name, including IDNA input. New zones allow up to 63 ASCII characters after conversion. Changing the domain replaces the zone. |
| `mode` | `primary` (default) or `secondary`. Changing the mode replaces the zone. |
| `primaries` | Set of one to eight public primary server IP addresses, required only for secondary zones. Changes replace the zone. |

The read-only `id` connects the zone to records. The read-only `status` reports the latest YDNS zone check (`ok`, `warning` or `error`). A new zone can show `warning` while publication and delegation are pending.

The provider reports `dnssec`, `audit_enabled` and `public` as **read-only** attributes. Manage these settings in YDNS. Terraform and OpenTofu reject them as configuration arguments and preserve external changes.

**Deleting or replacing a zone also deletes all records, host reservations and delegates, including objects outside this state.** Review replacement plans carefully. For important zones, consider adding `lifecycle { prevent_destroy = true }` to the resource. This guard only applies while the block remains in configuration.

## Secondary zones

```hcl
resource "ydns_zone" "secondary" {
  name      = "secondary.example.org"
  mode      = "secondary"
  primaries = ["192.0.2.53"]
}
```

Replace the example address with your public primary nameserver address. Verify ownership in the YDNS web interface to enable transfers. Secondary records come from the external primary and are read-only. API v2 omits the primary server list from reads, so the provider retains the configured addresses in state and cannot detect external address changes or import secondary zones.

## Import

Owners can import an existing primary zone by name or zone ID. Import its records separately.

```sh
terraform import ydns_zone.example example.org
```
