# Releasing the YDNS provider

The [test workflow](.github/workflows/test.yml) runs on pull requests, pushes to `main` and as a prerequisite for the [release workflow](.github/workflows/release.yml). Only the release job receives write access to repository contents. It publishes to `ydns/terraform-provider-ydns` on GitHub. Both registries use the same release.

## One-time setup

1. Make the GitHub repository public for registry distribution. Enable GitHub Actions and allow the release job to request `contents: write`. Protect `main` and restrict creation, updates and deletion of `v*` tags to release maintainers.
2. Create a GitHub Actions environment named `release`. Restrict its deployment policy to version tags and consider requiring approval. Only tag commits already merged into `main`. Review changes to the workflows and build configuration before approving a deployment.
3. Use a dedicated, passphrase-protected GPG signing key with a signing-capable primary key. Keep a secure backup and the revocation certificate outside CI. Confirm the full fingerprint with `gpg --list-secret-keys --fingerprint`.
4. Add the ASCII-armored private key as the environment secret `GPG_PRIVATE_KEY` and its passphrase as `PASSPHRASE`. GitHub supplies `GITHUB_TOKEN`. No YDNS API key is needed. Never commit signing material.

With an authenticated GitHub CLI and the correct key selected, the following commands stream the private key directly into the environment secret and prompt for the passphrase separately.

```sh
export GPG_FINGERPRINT='replace-with-full-fingerprint'
gpg --armor --export-secret-keys "$GPG_FINGERPRINT" | \
  gh secret set GPG_PRIVATE_KEY --env release --repo ydns/terraform-provider-ydns
gh secret set PASSPHRASE --env release --repo ydns/terraform-provider-ydns
gpg --armor --export "$GPG_FINGERPRINT"
```

The last command prints the **public** key for the registries. Verify its fingerprint before registration.

## Prepare a version

1. Update `CHANGELOG.md`, the [README](README.md), `docs/` and `examples/` as needed. Review the [registry manifest](terraform-registry-manifest.json) if the plugin protocol changes.
2. Run the tests and a local snapshot with GoReleaser v2.20.6. Use a clean checkout. Snapshot mode skips signing and publication.

```sh
go mod tidy -diff
go mod verify
go vet ./...
YDNS_TEST_CLI=1 go test -count=1 ./...
terraform fmt -check -recursive examples
tofu fmt -check -recursive examples
goreleaser check
goreleaser release --snapshot --skip=publish
```

3. Merge the reviewed changes into `main`. Check that the release commit is the intended commit and that the version is unused. Use a SemVer tag with a leading `v`. For a prerelease, use a suffix such as `-rc.1`.

```sh
git switch main
git pull --ff-only
git status --short
git tag -a v0.2.0 -m "Release v0.2.0"
git push origin v0.2.0
```

Pushing the tag starts the public release process. The workflow tests the tagged commit, checks its ancestry, imports the key and invokes [GoReleaser](.goreleaser.yml). The tag supplies the version embedded in the binary. Follow the [Actions run](https://github.com/ydns/terraform-provider-ydns/actions) and approve the environment deployment if configured.

## Verify the GitHub release

Expect six ZIP archives for `darwin`, `linux` and `windows` on `amd64` and `arm64`. Each includes the MIT license and a versioned executable. The remaining provider assets are the versioned registry manifest, the SHA-256 checksum list covering all six ZIPs and the manifest, and a binary detached GPG signature over that list.

In an empty directory with the trusted public key already imported, verify the signature against the expected fingerprint before checking the files.

```sh
version=0.2.0
gh release download "v$version" --repo ydns/terraform-provider-ydns
sums="terraform-provider-ydns_${version}_SHA256SUMS"
gpg --verify "$sums.sig" "$sums"
shasum -a 256 -c "$sums"
```

Never replace published artifacts or move a published tag. Fix problems in a new patch release. If a job fails, check whether any release or draft already exists before retrying.

## Register the first release

- **Terraform Registry** — Sign in with an account that administers the `ydns` organization. Add the public signing key for the organization in [Signing Keys](https://registry.terraform.io/settings/gpg-keys), then [publish the provider](https://developer.hashicorp.com/terraform/registry/providers/publishing) from the GitHub repository. The registry installs a webhook for later releases.
- **OpenTofu Registry** — Follow the [registry submission instructions](https://github.com/opentofu/registry#adding-providers-modules-or-gpg-keys-to-the-opentofu-registry). Submit the [public signing key](https://github.com/opentofu/registry/issues/new?template=provider_key.yml) and [provider repository](https://github.com/opentofu/registry/issues/new?template=provider.yml). Track both submissions until accepted.

For every release, verify both registries independently. Use a fresh directory per CLI without local mirrors or development overrides. Pin the exact released version in the README example, run `init`, check the reported signer and version, and run `validate`. Check that the registry shows the provider and `ydns_record` documentation. Allow time for indexing. If a registry misses a release, investigate its ingestion status before creating another tag.
