---
page_title: "ydns_record Resource - YDNS"
description: |-
  Manage one DNS record in an existing primary zone.
---

# ydns_record (Resource)

## Example usage

```terraform
resource "ydns_zone" "example" {
  name = "example.org"
}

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

## Arguments and attributes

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

## Import

Use the domain name or zone ID and the record ID separated by a slash. Match the canonical owner, content and current TTL in configuration before applying.

```shell
terraform import ydns_record.www example.org/RECORD_ID
```
