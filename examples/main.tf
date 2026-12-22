terraform {
  required_providers {
    krishiv = {
      source = "KrishivAI/krishiv"
    }
  }
}

# Reads KRISHIV_ENDPOINT and KRISHIV_TOKEN.
provider "krishiv" {}

resource "krishiv_workspace" "analytics" {
  name = "analytics"
}

resource "krishiv_team" "data" {
  name = "data"
}

resource "krishiv_service_principal" "ci" {
  name = "ci"
}

resource "krishiv_compute" "main" {
  workspace_id = krishiv_workspace.analytics.id
  name         = "main"
  size         = "small"
  idle_timeout = 900
}
