---
page_title: "YDNS Provider"
description: |-
  Manage DNS records in existing YDNS primary zones using API v2.
---

# YDNS Provider

Use a regular YDNS API key with owner or editor access to an existing primary zone. Supply the sensitive input through `TF_VAR_ydns_api_key` in your secret store.

## Example usage

```terraform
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

Set `zone_id` to the zone ID returned by [YDNS API v2](https://ydns.io/api/v2/openapi.json). The example creates an A record. Replace the documentation address before applying. Publication is asynchronous.

## Configuration

| Provider argument | Environment fallback | If omitted from both |
| --- | --- | --- |
| `api_key` | `YDNS_API_KEY` | Configuration fails |
| `endpoint` | `YDNS_ENDPOINT` | `https://ydns.io` |

Explicit provider arguments take precedence. Both values must be known during planning.

To use `YDNS_API_KEY` directly, omit the input variable and use an empty provider block. Specify custom endpoints as HTTPS origins without a path. HTTP is allowed on loopback for local development.
