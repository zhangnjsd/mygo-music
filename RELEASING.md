# Releasing

This repository, `zhangnjsd/mygo-music`, is where the app is released and
where installed apps look for updates: the repository the app came from was
deleted, and `mygo.json`'s `updates.github` points here. There is no other
remote to sync with.

1. Commit pending work, and run the tests:

   ```bash
   go test ./internal/...
   ```

2. Bump `version` in `mygo.json`, commit that alone, titled just the version,
   e.g. `0.2.6`, and push main:

   ```bash
   git push origin main
   ```

   That push is the release. `.github/workflows/release.yml` generates the
   release notes from the pull requests merged since the latest release, puts
   them at the top of `CHANGELOG.md` under `## 0.2.6`, commits them to main
   and tags that commit `v0.2.6`. Then it builds macOS, Windows and Linux,
   signs their updates and uploads the packages to a draft release. Once every
   platform is uploaded, it publishes the release and marks it the latest one,
   which installed apps update to. A version such as `1.3.0-beta.1` is
   published as a prerelease, which only apps that take prereleases update to.

   The run takes a while, so wait for it in the Actions tab. It needs
   `MYGO_UPDATER_PRIVATE_KEY` for updates, not Apple credentials. The changelog
   commit is on main afterwards, so pull before the next release.

3. Check what the install script downloads:

   ```bash
   curl -sL https://github.com/zhangnjsd/mygo-music/releases/latest/download/SHA256SUMS
   ```

## The notes

The notes are what the release page, the app's update window and
`CHANGELOG.md` all show. GitHub writes them from the pull requests merged
since the latest release, so changes pushed straight to main are not in them,
and they read as the pull requests were titled. Every `##` heading of the
notes becomes `###`, because MyGo takes a version's section up to the next
`## ` heading, and so does the workflow: a `##` heading inside the section
leaves it empty, and `mygo build` fails on it.

To write the notes yourself, put the `## 0.2.6` section at the top of
`CHANGELOG.md` before pushing the bump. The workflow keeps a section that is
already there.

## When a run fails

Nothing is published until every platform is uploaded. A build that fails
leaves the draft, the tag and the changelog commit in place, and "Re-run
failed jobs" in the Actions tab uploads what is missing and publishes.

If the run fails because `CHANGELOG.md` has no notes under the new version,
write that section, commit it to main and start the workflow with "Run
workflow" on main.

A push does not rebuild a version that is published already. To build a
version again, start the workflow by hand on main. Pushing a `v*` tag by hand
does the same for the version in that tag's `mygo.json`; a version older than
the latest release is published without being marked the latest one.

## Building from this machine

`mygo build` makes the installers, `SHA256SUMS` and the install scripts, and
`-upload` puts them in the release of the version, with the changelog's
section as its notes. `GH_TOKEN` is a token of this repository with
`contents: write`. `MYGO_UPDATER_PRIVATE_KEY` is the key of `mygo keygen`,
matching the public key in `mygo.json`; `-upload` requires it to sign the
automatic-update archives.

```bash
GH_TOKEN=... go tool mygo build \
  -platform windows/amd64,windows/arm64,linux/amd64,linux/arm64 -upload
```

macOS needs a Mac to build, but no Apple Developer certificate to package
or publish. Build and Release use ad hoc signing and skip notarization:

```bash
go tool mygo build -platform darwin/arm64,darwin/amd64 -sign - -skip-notarize
```

These DMGs are not Developer ID signed or notarized, so macOS may ask the
user to allow the app in Privacy & Security.

## The speech recognition libraries

Podcast captions run sherpa-onnx, whose libraries the app downloads with the
model from the `sherpa-onnx-<version>` release of this repository, not from the
app's own release: `internal/speech/natives.go` says where. They only change
with sherpa-onnx's version, in `scripts/sherpa`. Then pack them again, commit
the `internal/speech/natives.go` it writes, and upload them as a prerelease,
which never becomes the latest that updates look for:

```bash
go run ./scripts/sherpa -sign -
gh release create sherpa-onnx-2.0.1 --repo zhangnjsd/mygo-music \
  --prerelease --latest=false build/sherpa/*
```

Off a Mac, pack the platforms the release ships: `-platforms` leaves the macOS
libraries out, and an app there has no captions until they are packed on a Mac.

```bash
go run ./scripts/sherpa -platforms windows-amd64,windows-arm64,linux-amd64,linux-arm64
```

On a Mac, `-sign -` uses ad hoc signing, without an Apple Developer certificate,
for an app that is also ad hoc signed. If the app uses Developer ID signing
with hardened runtime library validation, pass its Developer ID instead so
that the libraries and app belong to the same team.

Keep the default platforms when regenerating the manifest to retain Windows
and Linux too. To add macOS to an existing library release, upload its four
new library assets before shipping the manifest that refers to them:

```bash
gh release upload sherpa-onnx-2.0.1 --repo zhangnjsd/mygo-music \
  build/sherpa/darwin-*.gz
```
