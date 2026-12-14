# Golden Output Harness

The golden harness is a byte-level behavior check for deterministic, offline `printing-press` commands and generated artifacts. It complements unit tests by catching user-visible output drift and printed CLI artifact drift.

Use golden tests as refactor confidence rails for the Printing Press. When changing internals, templates, pipeline plumbing, or broad architecture, a passing golden suite tells you the externally observable contracts captured by the fixtures did not move. That is the main purpose: preserve stable command output and generated artifact contracts through major machine changes, not exhaustively test every branch.

If a refactor changes machine code but claims behavior is identical, `scripts/golden.sh verify` should pass without fixture updates.

Golden cases must be deterministic, offline, and auth-free. Do not add cases that depend on network access, user credentials or env vars, `~/printing-press`, wall-clock timestamps unless normalized, machine-specific absolute paths unless normalized, or large generated printed CLI trees unless the compared subset is intentional.

Passing `scripts/golden.sh verify` only proves existing fixtures did not drift. It does not prove golden coverage is complete. When adding a new deterministic CLI behavior or artifact contract, explicitly decide whether the golden suite needs a new or expanded case. Add golden coverage when the behavior is user-visible command output or persisted generated artifacts that should remain stable across refactors. Prefer unit tests for narrow helper logic, branchy internals, or cases where a golden snapshot would duplicate a focused package test without proving a CLI-level contract.

Golden verification is byte-level, not compile-level. It can miss generator bugs where a template emits a call without its matching definition, or where the changed branch is not captured by the expected artifact subset. For generator/template changes that can alter emitted Go, also run `scripts/verify-generator-output.sh` so representative generated CLIs are built with `go build ./...`. Pass the specific golden case names that cover the touched variant when the default case set is not enough.

For PRs targeting `main`, `.github/workflows/golden.yml` delegates golden verification to Main CI's `full-golden` job. That job runs `bash scripts/golden.sh verify` and is the golden fixture set Mergify waits on through the aggregate `build-and-test` check. Do not open or mark a generator/template PR ready when only a cheaper `golden` signal is green and `full-golden` would fail; update and commit the matching fixture set first.

## Decision rubric

- **No golden update:** code changed but the captured external behavior is intentionally identical. Run `scripts/golden.sh verify`; it should pass unchanged.
- **Update an existing fixture:** the behavior already covered by a golden case intentionally changed. Run `scripts/golden.sh update`, then inspect and explain the exact expected diff.
- **Add or expand a fixture:** the change creates a new deterministic command output or persisted artifact contract that existing cases do not exercise. Add the smallest fixture that proves that contract.

Template changes under `internal/generator/templates/**` and parser changes that alter emitted contracts must carry their fixture updates in the same commit set. A PR that changes the generator contract but leaves stale goldens for a later push is incomplete.

## Fixture authoring

To add a case, create `testdata/golden/cases/<case-name>/`, add expected outputs under `testdata/golden/expected/<case-name>/`, and list behaviorally important generated files in `artifacts.txt` when the command creates artifacts. Prefer a small, high-signal artifact subset over snapshotting huge trees.

Keep golden artifacts contract-shaped. Snapshot the specific files or output fields that demonstrate the stable behavior. Do not include broad reports, whole generated trees, or incidental diagnostics just because the harness can capture them; unrelated fields make refactors noisy and weaken the signal.

Maintain `testdata/golden/fixtures/golden-api.yaml` as the purpose-built generated-CLI fixture for the Printing Press. When the machine gains deterministic generation capabilities that should survive major refactors, extend this fixture and add the smallest useful artifact comparison that proves the capability. Do not mutate this fixture for one printed CLI's edge case unless it represents a general machine behavior.

Device Sniff uses separate deterministic fixtures because device specs are protocol-native rather than OpenAPI-shaped. Use `device-sniff-ble-sample` and `device-sniff-ble-ambiguous` for BLE discovery output. Use `generate-device-ble`, `generate-device-ble-control`, `generate-device-ble-session`, and `generate-device-ble-opaque` for generated device CLI artifacts. Use `generate-browser-http-transport` for the browser-chrome-h2 `go.mod` emit (utls plus the x/crypto floor; quic-go only for chrome-h3).

## Failure handling

If `verify` fails, inspect `.gotmp/golden/actual/<case-name>/` and the generated `.diff` files. Decide whether the change is a regression or an intentional behavior change. If it is a regression, fix code. If it is intentional, run `scripts/golden.sh update`, review fixture diffs, and mention the golden update in the final summary.

Golden verification does not replace `go test ./...`, `go vet ./...`, `golangci-lint run ./...`, or `go build -o ./cli-printing-press ./cmd/cli-printing-press`. It is an additional check for behavior-sensitive changes and runs in CI as a separate `Golden` workflow, not as part of `go test ./...`.

## Generated `go.mod` fixtures are environment-sensitive

`internal/generator/templates/go.mod.tmpl` emits both the `go` directive (line 3) and the
`toolchain` directive (line 5) from `{{goDirectiveVersion}}` / `{{goToolchainVersion}}`. Both
resolve from `runtime.Version()` in `internal/generator/go_version.go` — that is, from the Go
toolchain **executing the generator**, not from this repository's `go.mod`. CI installs that
toolchain via `actions/setup-go` with `go-version-file: go.mod`, so bumping the repo's `go`
directive changes every generated `go.mod` fixture.

That much is deterministic. The trap is what happens next: after generation, `go mod tidy` runs
against the generated CLI. Where that build **succeeds**, tidy rewrites the file — it drops the
`toolchain` directive as redundant with an equal `go` directive, and it materialises transitive
`// indirect` requires. Where the build **fails**, tidy never rewrites and the raw template
output survives, `toolchain` line included.

The committed fixtures were captured in an environment where the generated CLI build fails —
see `testdata/golden/expected/generate-golden-api/dogfood.json`, which records
`"verdict": "WARN"` and `"could not build CLI binary: exit status 1"`. CI reproduces that state.
A contributor whose machine builds the generated CLI successfully will therefore get a
materially different result from `scripts/golden.sh update` than CI expects, and committing it
would silently flip that `dogfood.json` baseline from WARN to PASS.

**Rule: CI is the canonical environment for generated `go.mod` fixtures.** If a Go version bump
is the only intended change, edit the `go` and `toolchain` lines in the affected fixtures
directly and let CI's `full-golden` job adjudicate. Do not commit a local `scripts/golden.sh
update` result that also alters `dogfood.json` or adds `// indirect` blocks — that is your
machine's build succeeding, not a behaviour change.
