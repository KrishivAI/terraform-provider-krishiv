---
page_title: "krishiv_workspace Resource"
description: |-
  A workspace. Destroying it deletes the workspace; it can be restored until it is purged.
---

# krishiv_workspace

A workspace. Destroying it deletes the workspace; it can be restored until it is purged.

```terraform
resource "krishiv_workspace" "example" {
  name = "analytics"
}
```

## Arguments

- `name` (required): the name.

## Attributes

- `id`: the id.

## Import

`tofu import krishiv_workspace.example <id>`
