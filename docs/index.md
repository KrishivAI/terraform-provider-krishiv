---
page_title: "Krishiv provider"
description: |-
  Manage the resources of a Krishiv installation.
---

# Krishiv provider

```terraform
terraform {
  required_providers {
    krishiv = {
      source = "KrishivAI/krishiv"
    }
  }
}

provider "krishiv" {
  endpoint = "https://krishiv.example.com"
}
```

## Arguments

- `endpoint` (optional): URL of the installation. Default: `KRISHIV_ENDPOINT`.
- `token` (optional, sensitive): API token. Default: `KRISHIV_TOKEN`.
