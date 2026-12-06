# JustVoxel build model

JustVoxel follows the Home Server Project's shared Home Server Base 10 bootc composition model.

## Local development

JustVoxel can be developed and built locally using the source code, Containerfiles, build scripts, and validation tools provided in this repository.

Developers can adapt the existing build scripts, including jv-build.sh, to their own environments, registries, and development workflows.

The repository also provides GitHub Actions workflows that can serve as a reference for local builds or be adapted for independent GitHub-based development.

Refer to the following sections for the build toolchain, image composition, validation, and official upstream build process.

## Go build toolchain

Each local build or GitHub Actions run resolves the latest stable Go release
from the [official Go release feed](https://go.dev/dl/?mode=json). WebUI builds,
Management Agent builds, and Go source checks share that exact
major.minor.patch release for the run. The `go 1.25.0` module directives declare
the minimum compatible Go version.

Development hosts and CI use an existing bootstrap `go` command with native
toolchain switching. The Management Agent uses AlmaLinux's `golang` package
inside Home Server Base. Build scripts set an exact `GOTOOLCHAIN` for the process
and log the selected and effective versions. Go handles downloads, verification,
and caching. Resolution requires network access to the release feed. A toolchain
download also requires access to Go's module proxy and checksum database and a
writable Go module cache. Resolution and toolchain selection errors stop the build.

Local and CI Management Agent artifact cache keys include the resolved Go release.
A new Go release refreshes the compiled artifacts and uses the existing local
builder image and its Go caches.

## Parent image

JustVoxel consumes [Home Server Base 10](https://github.com/home-server-project/home-server-base-10) directly from the signed moving channel:

```text
ghcr.io/home-server-project/home-server-base-10:stable
```

Publishing workflows resolve the moving stable tag and verify its exact digest with Cosign. The same digest supplies Management Agent validation and appliance assembly.

The supported host-management model is bootc. No host-side rpm-ostree layering workflow is supported.

## Image composition

`Containerfile.dev` builds Development (`justvoxel-dev`), the full WebUI and integration showcase. VM and HWS build independently of Development. Their `Containerfile` runs the shared appliance build once in an internal Home Server Base stage with the current checkout’s WebUI binary, release metadata and verified Management Agent. HWS adds the hardware packages and configuration before finalization.

The appliance builds select the Switch matrix capability at compile time.
The Management Agent built with `justvoxel_dev` includes the in-process
runner and authenticated execution routes. `Containerfile.dev` installs
`management-agent-development`. `Containerfile` installs the untagged
`management-agent` for VM and HWS. Both assembly paths verify the compiled
capability. The WebUI reads capability from the installed Management Agent.

Run both Management Agent test configurations from the repository root
using the documented Go toolchain and Management Agent build dependencies.

```bash
source build_files/go-toolchain.sh
select_go_toolchain || exit 1
cd management
CGO_ENABLED=1 go test -mod=readonly ./cmd/justvoxel-management-agent -run '^TestSwitchMatrix'
CGO_ENABLED=1 go test -mod=readonly -tags justvoxel_dev ./cmd/justvoxel-management-agent -run '^TestSwitchMatrix'
cd ../webui
CGO_ENABLED=0 go test -mod=readonly ./internal/server -run '^TestSwitchMatrixWebUIProxyGate$'
cd ..
node --test tests/server-migration-switch.test.cjs
```

## GitHub pull request validation

For pull requests targeting the upstream `testing` branch, applicable changes run source checks and build and validate the Development image in GitHub Actions. The workflow verifies the Home Server Base 10 stable signature and compiles the Management Agent from source. It uses read-only repository access and runs without publishing images or using upstream private signing credentials.

The Development workflow's PR path filters exclude Markdown files and changes under `docs/`. Documentation-only PRs covered by those filters do not trigger an automatic Development build.

## Official Development publishing

Dispatch **Development** from `testing` to publish `ghcr.io/home-server-project/justvoxel-dev:testing`. It reuses the signed `ghcr.io/home-server-project/justvoxel-management-agent:testing` package when the inputs match. Otherwise it rebuilds, signs, and verifies that package. The signed testing package carries both Management Agent variants. Stable packages carry the untagged variant.

## Official VM and HWS Testing builds

Dispatch **Testing** from `testing` to build both products from the checked-out source for real appliance testing. Testing publishes `ghcr.io/home-server-project/justvoxel-vm:testing` and `ghcr.io/home-server-project/justvoxel-hws:testing`. It also publishes immutable tags with the build date, short commit, run ID, and attempt.

Development and Testing both use Home Server Base 10 stable and share the internal testing-channel Management Agent package. Both workflows verify the input identity, base digest, API version, and exact package digest signature before reuse.

## Official Stable releases

After source validation, image validation, and real appliance testing, open a pull request from this repository’s `testing` branch to `main`. The upstream **Protect main** ruleset requires a pull request and sets the required approval count to zero. The required `promotion` status check passes only when the promotion workflow verifies that the source is this repository’s `testing` branch. The ruleset blocks force pushes and branch deletion and has no bypass actors.

A push to `main` that matches the workflow path filters, a manual dispatch on `main`, or the Saturday 08:00 UTC schedule builds from the validated `main` revision. The push filters exclude Markdown files and changes under `docs/`. Stable uses its own internal verified `ghcr.io/home-server-project/justvoxel-management-agent:stable` package, rebuilding it when inputs change. Development has no stable tag. The stable appliance repositories are

- `ghcr.io/home-server-project/justvoxel-vm:stable`
- `ghcr.io/home-server-project/justvoxel-hws:stable`

CI rechunks Development and both products with a target of 127 layers and enforces a 128-layer limit. Published image digests are signed and verified with Cosign.

## ISO

After Stable publishes both products, manually dispatch **ISO** from `main`. The workflow builds the installer from this repository’s `installer/` at the dispatched revision. It checks both current stable tags with `cosign.pub` before building. At installation time, the wizard downloads the selected VM or HWS `:stable` image from GHCR. A later installation can therefore receive a newer stable image.

The workflow uploads one Actions artifact containing the ISO and its SHA256 checksum for 90 days. See the [installation guide](INSTALLER.md) and [installer design](INSTALLER-DESIGN.md).
