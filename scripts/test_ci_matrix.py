# Copyright 2026, Pulumi Corporation. All rights reserved.

"""Tests for automatic module sharding, history, and execution."""

import argparse
import base64
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import random
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from auto_shard import History, makespan, plan, read_history, test_cost


def load(name, filename):
    spec = importlib.util.spec_from_file_location(
        name, Path(__file__).with_name(filename)
    )
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


matrix = load("get_job_matrix", "get-job-matrix.py")
executor = load("run_test_shard", "run-test-shard.py")


class PlannerTests(unittest.TestCase):
    def test_cold_start_and_determinism(self):
        def discover(_):
            self.fail("Unknown packages must run whole")

        first = plan(["D", "C", "B", "A"], 2, History(), discover)
        self.assertEqual(
            [[w.package for w in b] for b in first], [["A", "C"], ["B", "D"]]
        )
        self.assertEqual(first, plan(["A", "B", "C", "D"], 2, History(), discover))
        self.assertTrue(
            all(w.tests is None and w.seconds > 0 for b in first for w in b)
        )
        self.assertEqual(plan([], 3, History(), discover), [])
        self.assertEqual(len(plan(["A"], 8, History(), discover)), 1)
        with self.assertRaises(ValueError):
            plan(["A"], 0, History(), discover)

    def test_automatically_split_heavy_package(self):
        history = History(
            packages={"a": 100, "b": 10}, tests={"a": {"TestA": 50, "TestB": 50}}
        )
        buckets = plan(["a", "b"], 2, history, lambda _: ["TestA", "TestB"])
        self.assertEqual(makespan(buckets), 60)
        self.assertEqual(
            sorted(w.tests for b in buckets for w in b if w.package == "a"),
            [["TestA"], ["TestB"]],
        )
        self.assertEqual(sum(w.package == "b" for b in buckets for w in b), 1)

    def test_affinity_when_parallel_tests_already_fit(self):
        history = History(
            packages={"a": 50},
            tests={"a": {"TestA": 50, "TestB": 50}},
            parallel={"a": {"TestA", "TestB"}},
        )
        buckets = plan(["a"], 2, history, lambda _: ["TestA", "TestB"])
        self.assertEqual(len(buckets), 1)
        self.assertIsNone(buckets[0][0].tests)

    def test_parallel_parents_share_subtest_slots(self):
        children = {name: {"one": 8, "two": 8} for name in ("TestA", "TestB")}
        history = History(
            packages={"p": 16},
            tests={"p": {"TestA": 16, "TestB": 16}},
            parallel={"p": {"TestA", "TestB"}},
            children={"p": children},
            scale={"p": 1},
        )
        buckets = plan(["p"], 2, history, lambda _: ["TestA", "TestB"], parallelism=2)
        self.assertEqual(len(buckets), 2)
        self.assertEqual(makespan(buckets), 8)
        self.assertEqual(
            test_cost(["TestA", "TestB"], history.tests["p"], set(), 2, children), 16
        )

    def test_setup_cost_discourages_splits(self):
        history = History(packages={"a": 100}, tests={"a": {"TestA": 2, "TestB": 2}})
        buckets = plan(["a"], 2, history, lambda _: ["TestA", "TestB"])
        self.assertEqual(len(buckets), 1)

    def test_new_and_deleted_tests(self):
        history = History(
            packages={"a": 100}, tests={"a": {"TestA": 50, "TestDeleted": 50}}
        )
        buckets = plan(["a"], 2, history, lambda _: ["TestA", "TestNew"])
        self.assertEqual(
            sorted(t for b in buckets for w in b for t in w.tests), ["TestA", "TestNew"]
        )

    def test_single_runner_preserves_whole_packages(self):
        history = History(packages={"a": 100}, tests={"a": {"TestA": 50, "TestB": 50}})
        buckets = plan(["a"], 1, history, lambda _: self.fail("No discovery needed"))
        self.assertIsNone(buckets[0][0].tests)

    def test_fragment_feedback_changes_estimate(self):
        history = History(
            packages={"a": 10},
            tests={"a": {"TestA": 100, "TestB": 100}},
            scale={"a": 1},
        )
        buckets = plan(["a"], 2, history, lambda _: ["TestA", "TestB"])
        self.assertEqual(makespan(buckets), 100)

    def test_every_current_test_assigned_exactly_once(self):
        randomizer = random.Random(42)
        for _ in range(50):
            inventory = {
                f"p{i}": [f"Test{j}" for j in range(randomizer.randint(1, 15))]
                for i in range(randomizer.randint(1, 8))
            }
            durations = {
                p: {t: randomizer.uniform(1, 100) for t in tests}
                for p, tests in inventory.items()
            }
            history = History(
                packages={p: sum(ts.values()) for p, ts in durations.items()},
                tests=durations,
            )
            count = randomizer.randint(1, 10)
            buckets = plan(
                inventory,
                count,
                history,
                inventory.__getitem__,
                package_parallelism=randomizer.randint(1, 2),
            )
            actual = [
                (w.package, t)
                for bucket in buckets
                for w in bucket
                for t in (inventory[w.package] if w.tests is None else w.tests)
            ]
            self.assertEqual(
                sorted(actual),
                sorted((p, t) for p, tests in inventory.items() for t in tests),
            )
            self.assertLessEqual(len(buckets), count)
            self.assertTrue(all(len({w.package for w in b}) == len(b) for b in buckets))

    def test_package_slots_and_affinity(self):
        history = History(packages={"a": 100, "b": 100})
        buckets = plan(["a", "b"], 1, history, lambda _: [], package_parallelism=2)
        self.assertEqual(makespan(buckets, 2), 100)
        history = History(
            packages={"a": 100},
            tests={"a": {"TestA": 25, "TestB": 25, "TestC": 25, "TestD": 25}},
        )
        buckets = plan(
            ["a"], 2, history, lambda _: list(history.tests["a"]), package_parallelism=2
        )
        self.assertEqual(len(buckets), 2)
        self.assertEqual(makespan(buckets, 2), 50)
        self.assertTrue(all(len(b) == 1 for b in buckets))

    def test_parallel_cost(self):
        durations = {"a": 10, "b": 20, "c": 30}
        self.assertEqual(test_cost(list(durations), durations, {"b", "c"}, 2), 40)
        self.assertEqual(test_cost(list(durations), durations, {"b", "c"}, 1), 60)


class HistoryTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)

    def report(self, name, events, manifest=None):
        path = self.root / (name + ".json")
        path.write_text("".join(json.dumps(e) + "\n" for e in events))
        if manifest:
            path.with_suffix(".meta").write_text(json.dumps(manifest))
        return path

    def events(self, duration=10):
        return [
            {"Package": "p", "Test": "TestA", "Action": "pass", "Elapsed": duration},
            {"Package": "p", "Action": "pass", "Elapsed": duration + 2},
        ]

    def manifest(self, **kwargs):
        return {
            "profile": "linux",
            "package": "p",
            "tests": None,
            "attempt": 1,
            "returncode": 0,
            "wall_seconds": 15,
            **kwargs,
        }

    def test_profile_selection_and_legacy_fallback(self):
        reports = [
            self.report("legacy", self.events(100)),
            self.report("linux", self.events(), self.manifest()),
            self.report("windows", self.events(200), self.manifest(profile="windows")),
        ]
        history = read_history(reports, "linux")
        self.assertEqual(history.packages, {"p": 12})
        self.assertEqual(history.tests, {"p": {"TestA": 10}})
        self.assertEqual(history.overhead, {"p": 3})
        self.assertEqual(history.setup, {"p": 2})
        self.assertEqual(read_history(reports, "new").packages, {"p": 102})

    def test_fragments_do_not_become_whole_package_samples(self):
        report = self.report("fragment", self.events(), self.manifest(tests=["TestA"]))
        history = read_history([report], "linux")
        self.assertEqual(history.packages, {})
        self.assertEqual(history.tests, {"p": {"TestA": 10}})
        self.assertEqual(history.scale, {"p": 1})

    def test_keep_completed_tests_from_incomplete_packages(self):
        reports = [
            self.report("retry", self.events(), self.manifest(attempt=2)),
            self.report(
                "failed",
                [{"Package": "p", "Test": "TestA", "Action": "pass", "Elapsed": 1}],
            ),
            self.report("bad", []),
        ]
        reports[-1].write_text("not json")
        with contextlib.redirect_stderr(io.StringIO()):
            history = read_history(reports, "linux")
        self.assertEqual(history.tests, {"p": {"TestA": 1}})
        self.assertEqual(history.packages, {})
        self.assertEqual(history.scale, {})

    def test_incomplete_context_can_trigger_split(self):
        events = [
            {"Package": "p", "Test": test, "Action": "pass", "Elapsed": 100}
            for test in ("TestA", "TestB")
        ]
        report = self.report(
            "partial", events, self.manifest(returncode=None, wall_seconds=0)
        )
        history = read_history([report], "linux")
        buckets = plan(["p"], 2, history, lambda _: ["TestA", "TestB", "TestNew"])
        self.assertEqual(len(buckets), 2)
        self.assertTrue(all(w.tests is not None for b in buckets for w in b))
        self.assertEqual(history.overhead, {})
        self.assertEqual(read_history([report], "windows").tests, {})

    def test_descendants_and_pause_wait(self):
        def event(action, test, time, **extra):
            return {
                "Package": "p",
                "Action": action,
                "Test": test,
                "Time": f"2026-01-01T00:00:{time:02d}Z",
                **extra,
            }

        events = [
            event("run", "TestA", 0),
            event("pause", "TestA", 1),
            event("cont", "TestA", 10),
            event("run", "TestA/child", 10),
            event("pass", "TestA/child", 20, Elapsed=10),
            event("pass", "TestA", 20, Elapsed=0),
            {"Package": "p", "Action": "pass", "Elapsed": 20},
        ]
        history = read_history([self.report("parallel", events)], "linux")
        self.assertEqual(history.tests["p"]["TestA"], 11)
        self.assertEqual(history.parallel, {"p": {"TestA"}})

    def test_parallel_leaf_history(self):
        events = []
        for parent in ("TestA", "TestB"):
            events += [
                {
                    "Package": "p",
                    "Test": parent,
                    "Action": "pause",
                    "Time": "2026-01-01T00:00:00Z",
                }
            ]
            for leaf in ("one", "two"):
                events += [
                    {"Package": "p", "Test": parent + "/" + leaf, "Action": "pause"},
                    {
                        "Package": "p",
                        "Test": parent + "/" + leaf,
                        "Action": "pass",
                        "Elapsed": 8,
                    },
                ]
            events += [{"Package": "p", "Test": parent, "Action": "pass", "Elapsed": 0}]
        events += [{"Package": "p", "Action": "pass", "Elapsed": 16}]
        history = read_history(
            [self.report("nested", events, self.manifest(parallelism=2))], "linux"
        )
        self.assertEqual(history.scale["p"], 1)
        self.assertEqual(history.setup["p"], 0)
        self.assertEqual(history.own["p"], {"TestA": 0, "TestB": 0})
        self.assertEqual(
            history.children["p"]["TestA"], {"TestA/one": 8, "TestA/two": 8}
        )
        buckets = plan(["p"], 2, history, lambda _: ["TestA", "TestB"], parallelism=2)
        self.assertEqual(makespan(buckets), 8)

    def test_invalid_shapes_and_nonfinite_timings(self):
        reports = [
            self.report("scalar", [1]),
            self.report("infinity", self.events(float("inf"))),
            self.report("negative", self.events(-5)),
        ]
        with contextlib.redirect_stderr(io.StringIO()):
            history = read_history(reports, "linux")
        self.assertEqual(history.tests, {})
        self.assertEqual(history.packages, {})

    def test_percentile(self):
        reports = [self.report(str(i), self.events(i)) for i in range(1, 21)]
        self.assertEqual(read_history(reports, "linux").tests["p"]["TestA"], 17)


class MatrixTests(unittest.TestCase):
    @patch.object(matrix, "read_history", return_value=History())
    def test_generated_commands(self, _history):
        suites = matrix.make_package_suites(
            ["b", "a"], matrix.PartitionModule("pkg", 2), ["all"], "linux"
        )
        self.assertEqual(len(suites), 2)
        payload = json.loads(base64.b64decode(suites[0]["command"].split()[-1]))
        self.assertEqual(
            payload,
            {
                "module": "pkg",
                "tags": ["all"],
                "profile": "linux",
                "package_parallelism": 2,
                "work": [{"package": "a", "tests": None}],
            },
        )

    @patch.object(matrix, "run_list_tests", return_value=["TestA", "TestB"])
    @patch.object(
        matrix,
        "read_history",
        return_value=History(
            packages={"p": 100}, tests={"p": {"TestA": 50, "TestB": 50}}
        ),
    )
    def test_one_owner_for_platform_specific_tests(self, _history, _tests):
        suites = matrix.make_package_suites(
            ["p"], matrix.PartitionModule("pkg", 2), ["all"]
        )
        work = [
            w
            for s in suites
            for w in json.loads(base64.b64decode(s["command"].split()[-1]))["work"]
        ]
        self.assertEqual(sum("scheduled_tests" in w for w in work), 1)
        self.assertEqual(
            next(w["scheduled_tests"] for w in work if "scheduled_tests" in w),
            ["TestA", "TestB"],
        )

    def test_combining_include_and_legacy_matrices(self):
        args = argparse.Namespace(
            matrices=[
                "{}",
                '{"include":[{"platform":"linux"}]}',
                '{"platform":["windows"]}',
            ]
        )
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            matrix.combine_matrices(args)
        self.assertEqual(
            json.loads(output.getvalue()),
            {"include": [{"platform": "linux"}, {"platform": "windows"}]},
        )

    @patch.object(matrix.sp, "run")
    def test_discovery_ignores_diagnostics_and_benchmarks(self, run):
        run.return_value.stdout = (
            "diagnostic message\nTestA\nExampleA\nFuzzA\nBenchmarkA\nok package 0.1s\n"
        )
        matrix.run_list_tests.cache_clear()
        self.assertEqual(
            matrix.run_list_tests("pkg", ("all",), "p"), ["TestA", "ExampleA", "FuzzA"]
        )

    @patch.object(
        matrix.sp,
        "run",
        side_effect=subprocess.CalledProcessError(1, "go", stderr="no files"),
    )
    def test_failed_discovery_falls_back_to_whole_package(self, _run):
        matrix.run_list_tests.cache_clear()
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(matrix.run_list_tests("pkg", ("all",), "p"), [])


class ExecutorTests(unittest.TestCase):
    @patch.object(
        executor.shutil, "which", return_value="C:/Program Files/Git/bin/bash.exe"
    )
    @patch.object(executor.subprocess, "run")
    def test_failures_do_not_skip_other_packages(self, run, _which):
        run.side_effect = [
            subprocess.CompletedProcess([], 1),
            subprocess.CompletedProcess([], 0),
        ]
        payload = {
            "module": "pkg",
            "tags": ["all"],
            "profile": "linux",
            "work": [
                {"package": "a", "tests": ["TestA", "TestB"]},
                {"package": "b", "tests": None},
            ],
        }
        self.assertEqual(executor.run(payload), 1)
        self.assertEqual(run.call_count, 2)
        # Windows CreateProcess cannot execute a shebang script directly.
        self.assertEqual(
            run.call_args_list[0].args[0],
            [
                "C:/Program Files/Git/bin/bash.exe",
                "./scripts/retry",
                "make",
                "gotestsum/pkg",
            ],
        )
        env = run.call_args_list[0].kwargs["env"]
        self.assertEqual(env["OPTS"], "-run ^(TestA|TestB)$")
        self.assertEqual(env["GO_TEST_PKG_PARALLELISM"], "1")
        self.assertEqual(run.call_args_list[1].kwargs["env"]["OPTS"], "")

    @patch.object(executor.subprocess, "run")
    def test_platform_specific_tests_are_added_to_owner(self, run):
        run.side_effect = [
            subprocess.CompletedProcess([], 0, "TestA\nTestB\nTestWindows\n", ""),
            subprocess.CompletedProcess([], 0),
        ]
        payload = {
            "module": "pkg",
            "tags": ["all"],
            "profile": "windows",
            "work": [
                {
                    "package": "p",
                    "tests": ["TestA"],
                    "scheduled_tests": ["TestA", "TestB"],
                }
            ],
        }
        self.assertEqual(executor.run(payload), 0)
        self.assertEqual(
            run.call_args.kwargs["env"]["OPTS"], "-run ^(TestA|TestWindows)$"
        )

    @patch.object(executor.subprocess, "run")
    def test_failed_target_discovery_fails_shard(self, run):
        run.return_value = subprocess.CompletedProcess([], 1, "", "compile failure")
        payload = {
            "module": "pkg",
            "tags": [],
            "profile": "windows",
            "work": [
                {"package": "p", "tests": ["TestA"], "scheduled_tests": ["TestA"]}
            ],
        }
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(executor.run(payload), 1)
        self.assertEqual(run.call_count, 1)


class SmokeTests(unittest.TestCase):
    @unittest.skipUnless(
        os.environ.get("CI_SHARD_SMOKE"),
        "Set CI_SHARD_SMOKE=1 to run the Go/gotestsum smoke test",
    )
    def test_real_go_execution_and_feedback(self):
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "module").mkdir()
            (root / "scripts").mkdir()
            for name in ("go-test.py", "retry"):
                shutil.copy2(scripts / name, root / "scripts" / name)
            (root / "scripts/integration_test_subsets.py").write_text(
                "INTEGRATION_TESTS = {}\n"
            )
            package = "github.com/pulumi/pulumi/ci-shard-fixture"
            (root / "module/go.mod").write_text(f"module {package}\n\ngo 1.23\n")
            (root / "module/fixture_test.go").write_text("""package fixture
import (
    "os"
    "testing"
)
func record(t *testing.T) {
    f, err := os.OpenFile(os.Getenv("SHARD_RECORD"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
    if err != nil { t.Fatal(err) }
    defer f.Close()
    if _, err := f.WriteString(t.Name()+"\\n"); err != nil { t.Fatal(err) }
}
func TestA(t *testing.T) { record(t) }
func TestB(t *testing.T) { record(t) }
func TestNew(t *testing.T) { record(t) }
""")
            for name in ("Other1", "Other2"):
                (root / "module" / name).mkdir()
                helper = (
                    (root / "module/fixture_test.go")
                    .read_text()
                    .partition("func TestA")[0]
                )
                (root / "module" / name / "other_test.go").write_text(
                    helper + f"func Test{name}(t *testing.T) {{ record(t) }}\n"
                )
            (root / "Makefile").write_text(
                "gotestsum/%:\n\tcd $* && python3 ../scripts/go-test.py -count=1 -p=1 $${OPTS} $${PKGS}\n"
            )
            payload = {
                "module": "module",
                "tags": [],
                "profile": "fixture",
                "package_parallelism": 2,
                "work": [
                    {"package": package + "/Other1", "tests": None},
                    {"package": package + "/Other2", "tests": None},
                    {
                        "package": package,
                        "tests": ["TestA"],
                        "scheduled_tests": ["TestA", "TestB"],
                    },
                ],
            }
            previous = os.getcwd()
            try:
                os.chdir(root)
                with patch.dict(
                    os.environ,
                    {
                        "SHARD_RECORD": str(root / "executed"),
                        "PULUMI_TEST_RETRIES": "0",
                    },
                ):
                    self.assertEqual(executor.run(payload), 0)
                    self.assertEqual(
                        executor.run(
                            {
                                **payload,
                                "work": [{"package": package, "tests": ["TestB"]}],
                            }
                        ),
                        0,
                    )
            finally:
                os.chdir(previous)
            self.assertEqual(
                sorted((root / "executed").read_text().splitlines()),
                ["TestA", "TestB", "TestNew", "TestOther1", "TestOther2"],
            )
            manifests = [
                json.loads(p.read_text())
                for p in (root / "test-results").glob("*.meta")
            ]
            self.assertEqual(len(manifests), 4)
            self.assertTrue(
                all(m["attempt"] == 1 and m["returncode"] == 0 for m in manifests)
            )
            history = read_history((root / "test-results").glob("*.json"), "fixture")
            self.assertEqual(
                set(history.packages), {package + "/Other1", package + "/Other2"}
            )
            self.assertEqual(set(history.tests[package]), {"TestA", "TestB", "TestNew"})


if __name__ == "__main__":
    unittest.main()
