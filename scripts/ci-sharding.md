# Go CI sharding

`get-job-matrix.py generate-matrix --partition-module MODULE N` balances the
selected tests within one Go module across **at most N runners**. Platform,
version-set, build tags, coverage mode, and test kind remain separate execution
configurations. Non-Go suites remain separate jobs. No package-specific shard
counts are needed.

Packages normally run whole. Historical timing can justify splitting an expensive
package into groups of top-level tests, each retaining its entire subtest tree.
The planner prefers keeping packages together when their existing parallelism or
repeated setup makes splitting unhelpful. It is a deterministic heuristic, not a
claim of optimal scheduling; a single long top-level test is still indivisible.

Each runner uses two package slots (one on Windows), matching the existing CI
package concurrency. Each invocation uses `-p=1`; the executor owns package-level
scheduling. Tests within a package retain CI's normal `-parallel` setting. Different
packages require separate invocations because their test filters can differ. The
executor retries each invocation independently, continues other invocations after
a failure, and fails the shard if any invocation exhausts its retries.

## Coverage and discovery

The inventory comes from the current checkout, not from historical reports.
Packages without history run whole with a nonzero estimated cost. Only candidate
packages need test enumeration, which compiles their test binaries and may execute
`TestMain`. If planner-side enumeration fails, the package runs whole on its target
runner instead.

Planning occurs on Linux, so its test list is not authoritative for other platforms
or toolchain versions. For every split package, exactly one fragment enumerates
tests again on its target runner and includes names absent from the plan. Other
fragments keep their disjoint selections. Failure of that enumeration fails the
fragment rather than silently dropping tests. Examples and fuzz seeds are included;
benchmarks and fuzz campaigns are not added to normal test runs.

## Timing feedback

Each executor invocation produces gotestsum JSON plus a sibling `.meta` file. Keep
them together when uploading, caching, or copying results. The metadata records the
execution profile, actual selection, attempt, parallelism, wall time, and exit status.
Filtered package timings are never treated as full-package observations.

Completed tests from first attempts feed the model, including successful tests in
failed or interrupted packages. Only completed packages calibrate execution/setup
costs. Context is written before launching tests so timeouts retain useful feedback.
Top-level test intervals include their
parallel descendants and exclude their own pause wait. For parents with direct
parallel leaf subtests, the model schedules those leaves against the shared Go
parallelism limit, rather than treating each parent's wall duration as independent.
Other subtree shapes retain conservative parent-duration estimates.
Observed package execution calibrates this model; invocation overhead and residual package setup
are charged for each fragment. This lets fragment observations update estimates
without needing periodic unfiltered package runs. Nested parallelism, shared
resources, and cold caches can still make predictions inaccurate.

Context-labelled observations take precedence over legacy observations for each
measurement. Legacy JSON bootstraps the model during migration, but lacks platform
and selection context. Missing or malformed history must not prevent tests from
running. CI retains roughly seven days of reports. The planner only restores timing
caches; the collector saves a new immutable cache for each run attempt. A full rerun
therefore replans using the previous attempt's results, rather than restoring a
cached planner input. Retrying failed jobs alone does not regenerate the matrix.
Planning restarts from whole
packages each time, so previously split packages can merge again without manual
configuration.

Use `-v` before `generate-matrix` to print each runner's predicted duration and work
selection to stderr. Matrix commands contain base64-encoded JSON plans; these are
ordinary data, not executable timing-report content.

Run the focused checks from the repository root:

```sh
python3 -m unittest discover -s scripts -p 'test_ci_matrix.py'
# Also exercise a temporary Go module through the real executor and gotestsum:
CI_SHARD_SMOKE=1 mise exec -- python3 -m unittest discover -s scripts -p 'test_ci_matrix.py'
ruff check scripts/auto_shard.py scripts/run-test-shard.py scripts/get-job-matrix.py scripts/go-test.py scripts/test_ci_matrix.py
mise exec -- actionlint .github/workflows/ci.yml .github/workflows/ci-run-test.yml
mise exec -- shellcheck scripts/retry
```
