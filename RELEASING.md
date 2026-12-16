# Releasing

Creating a version tag publishes the Go module. Maintainers coordinate tagging
separately from CI. Before tagging a reviewed commit on `main`, check the version
markers, changelog and downstream builds. Keep existing tags immutable, even if
a release needs a correction. Publish the fix in a new version.

## Never edit the version by hand

`internal/version.go` and the README install line are listed in `extra-files` in
`release-please-config.json` and are rewritten by the release pull request. Editing either by
hand puts them out of step with the tag, and the constant is not decorative: it is sent as
`X-Orca-Client` on every request, so a wrong value misreports the client version in the
deployment's logs.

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
