---
page_title: "krishiv_service_principal Resource"
description: |-
  A service principal of the organization.
---

# krishiv_service_principal

A service principal of the organization.

```terraform
resource "krishiv_service_principal" "example" {
  name = "analytics"
}
```

## Arguments

- `name` (required): the name.

## Attributes

- `id`: the id.

## Import

`tofu import krishiv_service_principal.example <id>`
