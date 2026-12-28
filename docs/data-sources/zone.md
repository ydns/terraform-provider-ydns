---
page_title: "ydns_zone Data Source - YDNS"
description: |-
  Look up an accessible zone by domain name.
---

# ydns_zone (Data Source)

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
