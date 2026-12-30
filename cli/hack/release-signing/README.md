# CLI release signing

**Off for now.** Released CLIs update themselves (`cli/internal/selfupdate`)
and verify each binary against the release's `checksums.txt`, fetched over
HTTPS from GitHub. That protects against corruption and tampering in
transit, but not against a compromised release. This directory turns on the
next layer: an ed25519 signature (`checksums.txt.sig`) that every CLI
carrying the matching `selfupdate.PublicKey` requires. It covers the release's
tag and its `checksums.txt` (`selfupdate.SignedMessage`), so an old signed
release cannot come back as a newer one. Kube-DC Desktop checks the same
signature before it bundles a CLI.

**There is no way back.** Once a CLI with a key is released, it refuses every
release without a valid signature.

## Where the private key is

Only in the environment secret `KUBE_DC_UPDATE_SIGNING_KEY` of the GitHub
Environment `release` in kube-dc/kube-dc-public. That environment admits only
`v*` tags, which only repository admins can create, and needs an approval by
bohdaq or voatsap for each release. GitHub does not show a secret again, and
nobody keeps a copy.

**Before approving a run:** a run uses the workflow of the tagged commit, and
an approved one gets the key. Approve only a tag you expect, on a commit that is
on `main`.

## Turning it on

1. A repo admin of kube-dc-public runs `bash cli/hack/release-signing/setup.sh .`
   on their own computer, from a kube-dc checkout. It limits `v*` tags to
   admins, creates the environment and the key, and prints the public key.
2. In kube-dc-public, apply `cli-release-workflow.patch`: the job uses the
   environment, passes the secret to GoReleaser, and names its actions by
   commit. It also runs the CLI's own test of the switch before GoReleaser.
3. In one kube-dc commit, set `PublicKey` in
   `cli/internal/selfupdate/selfupdate.go` and add to `cli/.goreleaser.yaml`:

   ```yaml
   signs:
     - id: checksums
       artifacts: checksum
       cmd: go
       args: ["run", "./hack/signchecksums", "{{ .Tag }}", "${artifact}", "${signature}"]
       signature: "${artifact}.sig"
   ```

   A test refuses one without the other. Mirror the CLI as for any release.
4. Release. The run waits for the approval. It fails, and publishes nothing,
   when the secret is not the key in `PublicKey`, or when the CLI has a key and
   `.goreleaser.yaml` no `signs:` entry.
5. In kube-dc/ui, pin the release:
   `npm run bundle-cli --workspace @kube-dc/desktop -- --pin <tag> --public-key <key>`.

CLIs released before that have no key: they take the first signed release as
any other update.

## Rotating

`setup.sh . --rotate`, then steps 3 to 5 with the new key. CLIs that carry the
old public key stop updating themselves until they are installed again by hand
(`kube-dc update` refuses as well), so rotate only when the key is
compromised or lost.
