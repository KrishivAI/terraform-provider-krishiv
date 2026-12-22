---
page_title: "krishiv_compute Resource"
description: |-
  A compute of a workspace.
---

# krishiv_compute

A compute of a workspace.

```terraform
resource "krishiv_compute" "example" {
  workspace_id = krishiv_workspace.example.id
  name         = "main"
  size         = "small"
  idle_timeout = 900
}
```

## Arguments

- `workspace_id`, `name`, `size` (required): changing one replaces the compute.
- `kind`, `backend` (optional): changing a configured one replaces the compute.
- `profile`, `engine_setting`, `idle_timeout`, `url`, `flight_sql_url`, `trusts_install_root` (optional): changed in place.
  The API does not return `url` and `flight_sql_url`, so a change made outside this configuration is not seen.
  Removing `flight_sql_url` clears it. The API cannot clear `url`, so removing it from a compute is an error unless
  the same change also edits an argument that replaces the compute. `-replace` does not get past this error: to drop
  `url` alone, remove the resource from the configuration, apply, and add it back without `url`.
- `idle_timeout` is in seconds. The provider cannot set a compute to always on (no idle stop): leaving it out takes
  the default on create and keeps the current value afterwards.

## Attributes

- `id`: the id.

## Import

`tofu import krishiv_compute.example <workspace id>/<compute name>`
