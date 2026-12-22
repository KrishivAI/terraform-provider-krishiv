# Krishiv provider for OpenTofu and Terraform

Resources: `krishiv_workspace`, `krishiv_team`, `krishiv_service_principal`, `krishiv_compute`.
An example is in [examples/main.tf](examples/main.tf). Jobs follow once the API serves them.

Set `endpoint` and `token` in the provider block, or `KRISHIV_ENDPOINT` and `KRISHIV_TOKEN`.
Import a compute as `<workspace id>/<compute name>`, the others by id.

## Develop

`openapi.json` is a copy of the platform's document. After replacing it, run `go generate ./...`.

The tests run a real OpenTofu against a fake API:

```sh
TF_ACC=1 TF_ACC_TERRAFORM_PATH="$(command -v tofu)" TF_ACC_PROVIDER_HOST=registry.opentofu.org go test ./...
```

Apache-2.0.
