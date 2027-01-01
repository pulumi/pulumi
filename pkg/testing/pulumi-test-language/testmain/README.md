# Top-level language conformance tests

`testmain.Register` adds the compiled-in language conformance catalog to the
`*testing.M` supplied to a language host's `TestMain`, runs that runner once, and
manages shared language fixtures. Ordinary Go tests, benchmarks, examples, and
fuzz targets remain registered.

Cases keep their catalog names, including hyphens. After adopting this helper in
a language host, these are ordinary test selections:

```sh
go test . -list .
go test . -run '^l2-large-string$'
go test . -run '^l1-' -json
```

There is no `TestLanguage/` prefix. Names beginning with `internal-` are excluded,
just as they are from the conformance server's `GetLanguageTests` response.
Registration reads `tests.LanguageTests` from the linked Pulumi dependency; it
does not query an external catalog. Dependency changes to that catalog
participate in Go's normal build and test-result cache invalidation.

## Adopting the helper

Implement `testmain.Language` for the language host:

```go
type Language interface {
    Setup() error
    Run(t *testing.T, name string)
    Close() error
}
```

Then replace the old `TestLanguage` loop with:

```go
func TestMain(m *testing.M) {
    testmain.Register(m, &language{})
}
```

**Do not call `m.Run` separately.** `Register` owns that call and returns only on
success. Registration errors, failed tests, or cleanup errors are printed to
stderr and terminate the process with exit code 1.

`Setup` starts the language/conformance servers and prepares shared fixtures,
such as the core SDK. `Run` executes one named case and reports its result through
`t`; it may call `t.Parallel`, `t.Skip`, and `t.Cleanup` normally. `Close` releases
shared fixtures.

The lifetime contract is:

* `Setup` is called once, immediately before the first selected language case.
  Listing tests or selecting only ordinary tests calls neither `Setup` nor
  `Close`.
* `Run` is called only after successful setup. If setup returns an error, each
  selected language case fails without calling `Run`. Ordinary tests still run
  and retain their own pass/fail results.
* If setup was attempted, `Close` is called once after `m.Run` returns, whether
  setup succeeded or failed. It must handle partially initialized fixtures.
* Shared fixtures remain alive through all parallel tests, case-specific
  cleanups, and repetitions requested with `-count` or `-cpu`.
* A cleanup error fails the process/package, but completed tests retain their
  individual results in both verbose output and `go test -json`.

Because setup precedes `Run`, a case that skips inside `Run` still causes setup
and cleanup. Do not attach shared teardown to an individual case's `t.Cleanup`
or use its `t.Context` for shared servers. In contrast, case-specific resources
should use the case's `t.Cleanup` and `t.Context` normally.

As with other `TestMain` teardown, forced termination (such as a Go test timeout,
an unrecovered panic, or a killed process) can prevent `Close` from running.

For multiple language configurations, `Run` can use `t.Run` to execute variants
below each catalog name, such as `l1-empty/default` and `l1-empty/alternate`.

## Go compatibility

Go has no public API for adding top-level tests to an existing `testing.M`.
This helper uses a checked private-field address to append `testing.InternalTest`
entries to that runner. This is **not covered by Go's compatibility guarantee**.
The adapter accepts Go 1.26 and 1.27 only, verifies the field types, and reports an
error for an unsupported version/layout, registration after `m.Run`, or duplicate
names. Registration errors leave the runner unchanged and exit with code 1.

When supporting another Go minor version, review `testing.M` and run the
subprocess compatibility tests before extending the allowlist. Those tests cover
raw-name selection/listing, ordinary tests, JSON output, cache-enabled `go test`,
setup/cleanup failures, skips, parallelism, repetition/shuffling, timeouts,
profiling, coverage, benchmarks, examples, and fuzz seed execution.
