terraform {
  required_providers {
    ydns = {
      source  = "ydns/ydns"
      version = "~> 0.2.0"
    }
  }
}

variable "ydns_api_key" {
  type        = string
  sensitive   = true
  description = "Regular YDNS API key for the target instance."
}

provider "ydns" {
  api_key = var.ydns_api_key
}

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

resource "ydns_record" "alias" {
  zone_id = ydns_zone.example.id
  name    = "shop"
  type    = "CNAME"
  content = ydns_record.www.fqdn
}

output "www_record_id" {
  value = ydns_record.www.id
}
