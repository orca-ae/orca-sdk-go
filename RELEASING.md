# Releasing

The Go module has nothing to build: an annotated `vX.Y.Z` tag on `main` is the release, and
`proxy.golang.org` serves it from there. Only the `orca-team` maintainers and org admins can create
tags (the `restrict-release-tag-creation` ruleset), and tags can't be moved or deleted. Keep existing
tags immutable, even if a release needs a correction: publish the fix in a new version.

## Cutting a release

Tagging alone changes no file, so the version markers move first, in a reviewed pull request:

1. Open a pull request titled `chore(release): vX.Y.Z` that sets the version in
   `internal/version.go` (the `x-release-please-version` line) and in the README install line
   (between the `x-release-please` markers), moves the `## Unreleased` entries in `CHANGELOG.md`
   under `## [X.Y.Z]`, and bumps `.release-please-manifest.json`. Run the maintainer checks below.
2. Merge it. On the merge commit on `main`, with CI green:

   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z" <merge-commit-sha>
   git push origin vX.Y.Z
   gh release create vX.Y.Z --verify-tag --notes-from-tag
   ```

3. Check `go list -m github.com/orca-ae/orca-sdk-go@vX.Y.Z` resolves through the proxy.

## Never edit the version outside a release pull request

`internal/version.go` and the README install line must match the tag. The constant is not
decorative: it is sent as `X-Orca-Client` on every request, so a wrong value misreports the client
version in the deployment's logs. Change them only in the release pull request above.

Both carry markers that make them findable:

```go
const Version = "0.2.0" // x-release-please-version
```

```
<!-- x-release-please-start-version -->
...
<!-- x-release-please-end -->
```

## Release candidates

Coordinate a prerelease tag such as `v0.3.0-rc.1` with the maintainers when
a consumer needs to validate unreleased work. Prereleases sort below the stable version.

**Do not delete RC tags after promoting.** A consumer that has already resolved `v0.3.0-rc.1` has
it in their `go.sum`. `proxy.golang.org` keeps serving a version it has cached, but anyone who
resolves the module straight from git — through `GOPRIVATE` or `GOPROXY=direct` — needs the tag,
and deleting it breaks their build.

## Consuming a release

The module is public, so `go get` resolves it through `proxy.golang.org` and verifies it against
`sum.golang.org` like any other module:

```sh
go get github.com/orca-ae/orca-sdk-go@latest
```

No token or `GOPRIVATE` entry is needed. If a `GOPRIVATE` pattern you set for other modules
happens to match this one, narrow it: a module matched by `GOPRIVATE` skips the checksum database,
so nothing verifies what you download.

## Maintainer checks

Before merging a change to the exported API, and before merging a release pull request, a
maintainer builds the known downstream consumers against it. `scripts/detect-breaking-changes`
catches a signature change, but not a behaviour change a consumer relies on. For the Orca CLI:

```sh
cd ../orca-cli
go mod edit -replace github.com/orca-ae/orca-sdk-go=../orca-sdk-go
go build ./... && go test ./...
go mod edit -dropreplace github.com/orca-ae/orca-sdk-go
```

This needs the CLI's source; contributors don't.
