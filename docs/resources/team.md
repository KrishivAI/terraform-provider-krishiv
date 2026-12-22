---
page_title: "krishiv_team Resource"
description: |-
  A team of the organization.
---

# krishiv_team

A team of the organization.

```terraform
resource "krishiv_team" "example" {
  name = "analytics"
}
```

## Arguments

- `name` (required): the name.

## Attributes

- `id`: the id.

## Import

`tofu import krishiv_team.example <id>`
