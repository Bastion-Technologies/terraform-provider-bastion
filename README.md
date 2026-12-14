# Terraform provider for Bastion

Manage Bastion with Terraform, OpenTofu or Pulumi.

## Usage

```terraform
terraform {
  required_providers {
    bastion = {
      source = "bastion-technologies/bastion"
    }
  }
}

provider "bastion" {
  # Or set BASTION_API_KEY.
  api_key = var.bastion_api_key
}

resource "bastion_excluded_domain" "staging" {
  domain  = "staging.example.com"
  comment = "Pre-production"
}

resource "bastion_webhook" "alerts" {
  url    = "https://hooks.example.com/bastion"
  events = ["alert.created", "alert.status_changed"]
}

data "bastion_issue_findings" "recent_core" {
  module        = "core"
  updated_since = "2026-11-01T00:00:00Z"
}
```

Create the API key in your Bastion profile settings. It acts as you, with your permissions, on your
organisation only. Requests are limited to 300 per minute per key; the provider waits and retries
when it is throttled. The endpoint must use HTTPS, so the key is never sent in clear.

| | Name | API |
|---|---|---|
| Resource | `bastion_excluded_domain` | Domains (and their subdomains) left out of the scans |
| Resource | `bastion_webhook` | Webhooks receiving Cerbera alerts |
| Data source | `bastion_issue_findings` | Findings, one per finding, with stable ids |

See [the docs](docs/index.md) for every data source and resource.

### Pulumi

Pulumi uses the provider from the Terraform registry, with no Bastion-specific package:

```sh
pulumi package add terraform-provider bastion-technologies/bastion
```

This generates a local SDK in your Pulumi project's language.

## Development

Requires Go (the `go.mod` toolchain is downloaded automatically) and Terraform.

```sh
go build ./...
go test ./...          # unit tests, against a fake API
go generate ./...      # regenerate docs/ after a schema change
```

Acceptance tests call the real API and only run with `TF_ACC` set:

```sh
TF_ACC=1 BASTION_API_KEY=ak_... BASTION_ENDPOINT=https://app.<dev domain> go test -run '^TestAcc' ./...
```

To try a local build with Terraform, add a `dev_overrides` block to `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "bastion-technologies/bastion" = "/path/to/go/bin"
  }
  direct {}
}
```

then run `go install .` and use Terraform as usual (skip `terraform init`).

## Release

Push a `v*` tag. The `Release` workflow builds every platform with GoReleaser, signs the checksums
with GPG and publishes a GitHub release, which the Terraform registry picks up.

One-time setup:

- **`release` environment** holding `GPG_PRIVATE_KEY` and `GPG_PASSPHRASE` (an RSA or DSA key; the
  registry doesn't accept ECC), restricted to `v*` tags. Protect those tags with a ruleset, so only
  maintainers can trigger a signed release.
- **Repository secret:** `BASTION_ACCEPTANCE_API_KEY`, a key of a dedicated dev test organisation.
  The acceptance tests create and delete an excluded domain and a disabled webhook there.
- **Repository variable:** `BASTION_ACCEPTANCE_ENDPOINT`, the dev API URL.
- **Terraform registry:** sign in to registry.terraform.io with the GitHub organisation, add the
  GPG public key, then publish this repository.
- **OpenTofu registry:** open a "Submit new provider" issue on `opentofu/registry`, plus a
  signing key issue.
