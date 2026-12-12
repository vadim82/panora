# Release preparation

Build from a recorded revision. Verify package contents, notices and checksums,
and test the packages in isolated environments.
[Arch build](arch.md#build-from-a-recorded-revision) ·
[Ubuntu build](ubuntu.md#build-an-ubuntu-package) ·
[Installed checks](installed-release-checklist.md)

See [macOS development](macos-development.md#prepare-a-macos-release-archive)
for archive preparation. Public ad-hoc previews document the supported
architecture, minimum macOS version, checksum, and Gatekeeper behavior in
the release notes. Notarized releases require Developer ID signing.

## Draft a release on GitHub

As soon as the release commit lands on `main`, open **Actions → Draft release →
Run workflow**. Select `main` and enter the version as `X.Y.Z`. The workflow
builds the same commit for Arch x86-64, Ubuntu 26.04 amd64, and Apple silicon
while **Go** checks run. Before staging assets, it waits up to 45 minutes for
a successful **Go** run on that exact `main` commit. Failed or canceled checks
block the draft. The workflow checks the platform receipts and attaches the
packages, source archive, and checksums to one draft. The
draft job refuses to reuse an existing release or tag. For a rehearsal,
select **Build and stage artifacts without creating a GitHub draft** and
download the staged files from the workflow run.

## Publish a release

Review the draft notes and test the packages in isolated environments. The
macOS ZIP is an ad-hoc signed preview. Its receipt and draft notes record the
minimum macOS version, and Gatekeeper may block the download.

Open **Actions → Publish release → Run workflow**. Select `main` and enter
the tag as `vX.Y.Z`. The workflow publishes the draft, updates Homebrew,
and deploys the signed APT and pacman repositories together on GitHub Pages.
Publishing a stable draft from the GitHub release page starts the same updates.

To retry, run **Publish release** again with the same tag. The workflow
reuses the published GitHub release and any existing formula PR.

## Update the Homebrew formula

The Homebrew job in **Publish release** opens a formula PR for the newest
published stable release. The PR changes only the release tag and pinned source
commit. The workflow reuses an existing PR on retry and checks the exact PR
head against the generated change. It fetches the branch pushed before PR
creation and compares its commit with the PR head reported by GitHub. One Apple
silicon job verifies the published ZIP against its checksum and build receipt,
checks the extracted bundle, and exercises the formula install and
managed-service upgrade.
The release workflow builds and smoke-tests the ZIP before publication.
After the Go and Homebrew checks pass, the updater attempts a normal protected merge. GitHub
still enforces branch protection, review requirements and conversation
resolution. The Homebrew job summary links to the PR and reports any blocker.
If CI fails, fix the failure or rerun a transiently failed check before
retrying **Publish release**.

To enable unattended updates, [register and install a private GitHub App](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/registering-a-github-app)
on this repository only. Grant it repository **Contents** and **Pull requests**
write permissions and deactivate webhooks. Set the repository Actions
variable `PANORA_HOMEBREW_APP_CLIENT_ID` and the repository Actions secret
`PANORA_HOMEBREW_APP_PRIVATE_KEY`. The App opens the PR so GitHub starts
its ordinary checks. It also performs the protected merge so GitHub starts
the Go workflow on the resulting main commit. If the credential is missing
when an update is needed, the Homebrew job reports the configuration error.

## Stage a shared release

Build the Arch package, Ubuntu .deb and macOS archive from the same clean
revision and release version. For an untagged Arch build, set
`PANORA_RELEASE_VERSION=X.Y.Z`. Run staging where `dpkg-deb` is available.
It verifies the Ubuntu receipt, the exact package checksum and the .deb metadata,
along with the Arch recipe and the macOS receipt and archive.

```sh
mise exec -- task release:stage REVISION=HEAD VERSION=0.4.0 \
  ARCH_OUTPUT="$PWD/build/arch-release" MACOS_OUTPUT="$PWD/build/macos-release" \
  UBUNTU_OUTPUT="$PWD/build/ubuntu-release" OUTPUT="$PWD/build/staged-release"
```

Use the revision and version from your builds and choose a new staging directory
whose parent exists. Staging groups the verified artifacts locally.

## Publish signed pacman updates

The pacman jobs in **Publish release** update the signed package repository.
It checks the package name, checksum and source commit against the release,
signs the package and repository indexes, then deploys the signed files
to Panora's GitHub Pages site. It restores the signed indexes and rollback
packages from the live publication and GitHub Releases. An older release
cannot replace a newer index. The staged feed retains
the current package and two earlier versions, including detached signatures.
The indexes advertise the current release; install a retained signed package
URL with `pacman -U` to roll back.

The workflow uses only a dedicated signing subkey in the `pacman-signing`
environment. Keep the primary key offline. Before rotating the subkey, add
its public certificate to
[`packaging/pages/arch/panora-signing-key.asc`](../packaging/pages/arch/panora-signing-key.asc)
and publish the current release. Allow existing users time to reimport the
updated certificate. Replace the
`PANORA_PACMAN_SIGNING_SUBKEY` environment secret and
`PANORA_PACMAN_SIGNING_FINGERPRINT` environment variable together. Verify
the new subkey by dispatching the workflow against the current release.

## Publish signed APT updates

The APT job verifies the release’s exact .deb, checksum and build receipt before
signing the `resolute` index. The repository lists the current and previous
release for [downgrades](ubuntu.md#upgrade-and-remove). An older release cannot replace
the current index.

Keep the archive’s primary key offline. The `apt-signing` environment stores
the dedicated signing subkey in `PANORA_APT_SIGNING_SUBKEY`, its passphrase in
`PANORA_APT_SIGNING_PASSPHRASE`, and the subkey fingerprint in the
`PANORA_APT_SIGNING_FINGERPRINT` variable. The public certificate lives in
[`packaging/ubuntu/panora-archive-key.asc`](../packaging/ubuntu/panora-archive-key.asc).
Add the replacement subkey to the public certificate while the old subkey
still signs the index. Merge the certificate and dispatch **Publish release**
for the current tag. Give users time to refresh their keyring, then change the
environment credentials and dispatch again. Keep both public subkeys in the
certificate so the publisher can verify the previous index.

## Package repository retention and site budget

GitHub Releases keeps older release assets and checksums. Pages hosts the bounded
update feed. Pacman retains three package versions.
APT advertises two versions and keeps the immediately previous publication's
signed `InRelease`, both raw and gzip indexes under SHA256 and SHA512 by-hash
URLs, and every package those indexes reference. This normally needs three
.deb versions. A client using that previous publication can finish its index
and package downloads after one newer publication. Clients further behind must
run `apt update`; older downgrades use verified GitHub Release assets.
Retention advances only for a new release, so retrying a publication or rotating
its signer does not expire the previous publication. On the first transition
from the unbounded feed, APT preserves the full prior index and its packages;
the second new release reaches the normal three-package bound.

The workflow restores the exact signed indexes from the live site and checks
that the live baseline is still current before deploying. If a publish fails
or is canceled, run **Publish release** again with the same tag. This starts
from the live site and preserves the retention window if that tag is already
live. If the baseline cannot be verified, check the last successful Pages
deployment and the public feeds before retrying. A clean publish stages both
feeds together using the homepage and static files in
[`packaging/pages`](../packaging/pages).

The publisher checks the entire staged website before uploading the Pages
artifact. Its budget is **800,000,000 bytes**,
leaving headroom below GitHub Pages' 1 GB published-site limit for assets and
future growth. A failed budget check stops the update before deployment. Keep
older artifacts in GitHub Releases and review package or website growth before
retrying. The artifact includes only the package versions in the retention
window.

### Retire the package history

After the Actions-only publisher succeeds on the public site, verify fresh
installs, upgrades and downgrades at the existing APT and pacman URLs. Keep a
copy of the previous `gh-pages` tip outside the source repository for cutover
recovery, then remove the remote branch. Compare the packed Git size of normal
fresh clones before and after the cutover with `git count-objects -vH`.
Existing clones can run `git fetch --prune` followed by `git gc` to remove the
obsolete tracking branch and reclaim eligible objects. A fresh clone avoids
the old history immediately.

Run the signed rollover fixtures with:

```sh
python3 -m unittest discover -s tools -p 'test_stage_*repository.py'
```

APT requires Debian APT/OpenPGP tools; Arch
requires Linux, `repo-add`, `bsdtar`, `vercmp`, `zstd` and OpenPGP tools.
The APT fixture serves the previous signed release to a real APT client while
the server contains the new publication, then downloads an older package by
its recorded checksum. Fixtures use temporary signing keys and synthetic
packages; they never update public feeds.
