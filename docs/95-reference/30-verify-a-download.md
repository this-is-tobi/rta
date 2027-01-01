# Verify a download

Every release artifact rta publishes carries provenance you can check before you run it: the archives, the container image and the Helm chart. None of this is needed to use rta, and all of it is worth a minute before you put a binary where an agent can launch it.

## The release archive

The checksum proves the download is intact; the attestation proves the archive was built by this repository's release workflow from the tagged commit — provenance, not just integrity. `gh` wants you logged in for it (`gh auth login`):

```bash
os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
shasum -a 256 -c checksums.txt --ignore-missing     # sha256sum on Linux
gh attestation verify rta_*_"${os}"_"${arch}".tar.gz \
  --repo this-is-tobi/rta --source-ref refs/heads/main \
  --signer-workflow this-is-tobi/github-workflows/.github/workflows/attest-go.yml
```

Each flag holds one part of that sentence: `--repo` and `--source-ref` say whose code was built and from which branch, and `--signer-workflow` says which workflow signed it.

The release also carries a keyless cosign signature over `checksums.txt`, whose sha256 lines are what tie every archive to it. It is bound to two things, and both have to be checked. The identity of the certificate is the workflow that ran the signing step, the reusable one in [this-is-tobi/github-workflows](https://github.com/this-is-tobi/github-workflows) at its `v0` tag, which is why the identity below names that repository rather than this one. That workflow is public and any repository can call it, so the identity alone does not say whose file was signed: the repository and the branch that called it are in the certificate too, and the two `--certificate-github-workflow-` lines are what ties the signature to rta:

```bash
cosign verify-blob checksums.txt --bundle checksums.txt.cosign.bundle \
  --certificate-identity-regexp '^https://github.com/this-is-tobi/github-workflows/\.github/workflows/attest-go\.yml@refs/tags/v0$' \
  --certificate-github-workflow-repository this-is-tobi/rta \
  --certificate-github-workflow-ref refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## The container image

```bash
gh attestation verify oci://ghcr.io/this-is-tobi/rta:latest \
  --repo this-is-tobi/rta --source-ref refs/heads/main \
  --signer-workflow this-is-tobi/github-workflows/.github/workflows/attest-docker.yml
```

The cosign signature is the one an admission controller can enforce. It is bound to the reusable attestation workflow that signed the digest and to the repository that called it, and a policy has to name both, for the reason the archive's section gives:

```bash
cosign verify ghcr.io/this-is-tobi/rta:latest \
  --certificate-identity-regexp '^https://github.com/this-is-tobi/github-workflows/\.github/workflows/attest-docker\.yml@refs/tags/v0$' \
  --certificate-github-workflow-repository this-is-tobi/rta \
  --certificate-github-workflow-ref refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## The Helm chart

It moves on its own version stream, and the rta it deploys is its `appVersion`. Verify it the way you verify the image:

```bash
gh attestation verify oci://ghcr.io/this-is-tobi/charts/rta:<version> \
  --repo this-is-tobi/rta --source-ref refs/heads/main \
  --signer-workflow this-is-tobi/github-workflows/.github/workflows/attest-helm.yml
```

And its cosign signature, bound to the chart attestation workflow and to this repository the same way:

```bash
cosign verify ghcr.io/this-is-tobi/charts/rta:<version> \
  --certificate-identity-regexp '^https://github.com/this-is-tobi/github-workflows/\.github/workflows/attest-helm\.yml@refs/tags/v0$' \
  --certificate-github-workflow-repository this-is-tobi/rta \
  --certificate-github-workflow-ref refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Related

- [Installation](../10-getting-started/10-installation.md) — putting the verified binary on your `$PATH`
- [Other ways to install](../10-getting-started/40-other-ways-to-install.md) — the image and the chart
