terraform {
  required_providers {
    ydns = {
      source  = "registry.terraform.io/ydns/ydns"
      version = "0.1.0"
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

variable "zone_id" {
  type        = string
  description = "ID of an existing primary zone."
}

resource "ydns_record" "www" {
  zone_id = var.zone_id
  name    = "www"
  type    = "A"
  ttl     = 300
  content = "192.0.2.10"
}

resource "ydns_record" "alias" {
  zone_id = var.zone_id
  name    = "shop"
  type    = "CNAME"
  content = ydns_record.www.fqdn
}

output "www_record_id" {
  value = ydns_record.www.id
}
