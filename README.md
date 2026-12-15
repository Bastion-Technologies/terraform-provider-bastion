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
```

Create the API key in your Bastion profile settings. It acts as you, with your permissions, on your
organisation only. Requests are limited to 300 per minute per key; the provider waits and retries
when it is throttled. The endpoint must use HTTPS, so the key is never sent in clear.

The provider has no resources or data sources yet: they are added as the Bastion API endpoints
they rely on become public. See [the docs](docs/index.md) for the provider configuration.

### Pulumi

Pulumi uses the provider from the Terraform registry, with no Bastion-specific package:

```sh
pulumi package add terraform-provider bastion-technologies/bastion
```

This generates a local SDK in your Pulumi project's language.

## Development

Requires Go (the `go.mod` toolchain is downloaded automatically). `go generate` also needs
Terraform.

```sh
go build ./...
go test ./...
go generate ./...      # regenerate docs/ after a schema change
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
- **Terraform registry:** sign in to registry.terraform.io with the GitHub organisation, add the
  GPG public key, then publish this repository.
- **OpenTofu registry:** open a "Submit new provider" issue on `opentofu/registry`, plus a
  signing key issue.
