# Changelog

## 0.2.0

### Added

- Create and delete primary and secondary zones with the new `ydns_zone` resource. Reference `ydns_zone.example.id` from records to let Terraform or OpenTofu manage creation and deletion order.
- Look up existing or delegated zones by domain name with `data "ydns_zone"`. This lets you manage records without taking ownership of the zone's lifecycle.
- Import primary zones by domain name or ID. Record imports now also accept `example.org/RECORD_ID`.
- Read the zone status, DNSSEC status (`dnssec`), audit logging (`audit_enabled`) and public host registration (`public`). These attributes are read-only.

### Upgrade notes

- Change a `~> 0.1.0` constraint to `~> 0.2.0` and run `terraform init -upgrade` or `tofu init -upgrade`. Existing `zone_id` values and `ZONE_ID/RECORD_ID` imports still work.
- **Deleting or replacing a managed zone removes all of its records, host reservations and delegates, including those outside this state.** Use the data source if you only want to manage records.
- Secondary zones require ownership verification in YDNS. Their records are read-only. API v2 does not return primary server addresses, so secondary zones cannot be imported.

## 0.1.0

### Added

- Manage individual records in YDNS primary zones through API v2 with Terraform and OpenTofu.
- Import existing records by zone and record ID, detect drift and expose canonical DNS values.
- Configure bearer authentication and custom instance URLs through provider arguments or environment variables.
- Build signed releases for Linux, macOS and Windows on AMD64 and ARM64.
