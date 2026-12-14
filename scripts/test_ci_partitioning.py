# Copyright 2026, Pulumi Corporation.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Exercise the same gotestsum fork and Go test discovery used by the CI matrix."""

from collections import Counter
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parent.parent
SPEC = importlib.util.spec_from_file_location("job_matrix", ROOT / "scripts/get-job-matrix.py")
assert SPEC is not None and SPEC.loader is not None
MATRIX = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = MATRIX
SPEC.loader.exec_module(MATRIX)

LANGUAGES = [
    ("github.com/pulumi/pulumi/sdk/pcl/v3/cmd/pulumi-language-pcl", "sdk/pcl/cmd/pulumi-language-pcl", 4),
    ("github.com/pulumi/pulumi/sdk/go/pulumi-language-go/v3", "sdk/go/pulumi-language-go", 8),
    ("github.com/pulumi/pulumi/sdk/nodejs/cmd/pulumi-language-nodejs/v3", "sdk/nodejs/cmd/pulumi-language-nodejs", 8),
    ("github.com/pulumi/pulumi/sdk/python/cmd/pulumi-language-python/v3", "sdk/python/cmd/pulumi-language-python", 8),
]


def selected_tests(suite, names):
    """Interpret the anchored Go -run expression in a generated shell command."""
    options = next(word.removeprefix("OPTS=") for word in shlex.split(suite["command"]) if word.startswith("OPTS="))
    flag, pattern = shlex.split(options)
    if flag != "-run" or not pattern.startswith("^(") or not pattern.endswith(")$"):
        raise AssertionError(f"unexpected test selection: {options}")
    return [name for name in names if re.search(pattern, name)]


def timing_events(package, cases):
    """Synthetic timing observations, not measurements of the named conformance cases."""
    common = {"Time": "2026-12-01T00:00:00Z", "Package": package}
    events = [{**common, "Action": "start"}]
    for name, elapsed in cases.items():
        events.extend([
            {**common, "Action": "run", "Test": name},
            {**common, "Action": "pass", "Test": name, "Elapsed": elapsed},
        ])
    events.append({**common, "Action": "pass", "Elapsed": sum(cases.values())})
    return "".join(json.dumps(event) + "\n" for event in events)


class PartitioningTests(unittest.TestCase):
    def test_listing_preserves_raw_names(self):
        output = "TestOrdinary\nl1-empty\nl2-large-string\nok-case\npolicy-simple\nok\texample/pkg\t0.01s\n"
        with patch.object(MATRIX.sp, "run", return_value=subprocess.CompletedProcess([], 0, stdout=output)):
            self.assertEqual(MATRIX.run_list_tests("unused", []), [
                "TestOrdinary", "l1-empty", "l2-large-string", "ok-case", "policy-simple",
            ])

    def test_weighted_cases_survive_unrelated_reports(self):
        package = "example/language"
        weights = {"l2-large-string": 100, "policy-simple": 30, "provider-simple": 20,
                   "TestOrdinary": 2, "l1-empty": 1}
        with tempfile.TemporaryDirectory() as directory:
            reports = Path(directory) / "reports"
            reports.mkdir()
            (reports / "00-unrelated.json").write_text(
                timing_events("example/unrelated", {"TestUnrelated": 500}), encoding="utf-8")
            (reports / "10-mixed.json").write_text(
                timing_events("example/other", {"TestOther": 1000}) + timing_events(package, weights),
                encoding="utf-8")
            (reports / "20-empty.json").touch()
            patterns = MATRIX.split_package_timings({package, "example/missing"}, str(reports),
                                                    str(Path(directory) / "filtered"))
            self.assertEqual(list((Path(directory) / "filtered" / "0").glob("*.json")),
                             [Path(directory) / "filtered" / "0" / "10-mixed.json"])
            suites = MATRIX.run_gotestsum_ci_matrix_single_package(
                MATRIX.PartitionPackage(package, "unused", 2), list(weights), ["all"], patterns[package])
            assignments = [selected_tests(suite, weights) for suite in suites]
            self.assertEqual(Counter(name for names in assignments for name in names), Counter(weights.keys()))
            self.assertEqual(sorted(sum(weights[name] for name in names) for names in assignments), [53, 100])
            self.assertIn(["l2-large-string"], assignments)
            missing = MATRIX.run_gotestsum_ci_matrix_single_package(
                MATRIX.PartitionPackage("example/missing", "unused", 2), list(weights), [],
                patterns["example/missing"])
            self.assertEqual(sorted(len(selected_tests(suite, weights)) for suite in missing), [2, 3])

    def test_timing_normalization_is_limited_to_language_hosts(self):
        packages = {package for package, _, _ in LANGUAGES}
        self.assertEqual(MATRIX.LANGUAGE_CONFORMANCE_PACKAGES, packages)
        patterns = {package: f"filtered/{index}/*.json" for index, package in enumerate(sorted(packages))}
        items = [MATRIX.PartitionPackage(package, "unused", 2)
                 for package in [*patterns, "example/ordinary"]]
        with patch.object(MATRIX, "split_package_timings", return_value=patterns) as split, \
             patch.object(MATRIX, "run_list_tests", return_value=["TestOrdinary"]), \
             patch.object(MATRIX, "run_gotestsum_ci_matrix_single_package", return_value=[]) as partition:
            MATRIX.get_matrix(MATRIX.JobKind.INTEGRATION_TEST, [], [], items, [], [])
        self.assertEqual(split.call_args.args[0], packages)
        self.assertEqual(
            {call.args[0].package: call.args[3] for call in partition.call_args_list},
            {**patterns, "example/ordinary": str(ROOT / "scripts" / ".." / "test-results" / "*.json")},
        )

    def test_real_language_catalogs_partition_without_setup(self):
        # -list must work before SDKs and language executors have been built in the matrix job.
        with tempfile.TemporaryDirectory() as directory:
            for package, relative, partitions in LANGUAGES:
                with self.subTest(language=relative):
                    names = MATRIX.run_list_tests(str(ROOT / relative), ["all"])
                    cases = [name for name in names if name[0].islower()]
                    self.assertIn("l1-empty", cases)
                    self.assertIn("l2-large-string", cases)
                    self.assertTrue(all("/" not in name for name in cases))
                    self.assertFalse(any(name.startswith("internal-") for name in cases))
                    suites = MATRIX.run_gotestsum_ci_matrix_single_package(
                        MATRIX.PartitionPackage(package, relative, partitions), names, ["all"],
                        str(Path(directory) / "*.json"))
                    assignments = [selected_tests(suite, names) for suite in suites]
                    self.assertEqual(len(assignments), partitions)
                    self.assertEqual(Counter(name for group in assignments for name in group), Counter(names))
                    self.assertTrue(all(any(name in cases for name in group) for group in assignments))

    def test_conformance_script_selects_raw_cases_in_every_language(self):
        with tempfile.TemporaryDirectory() as directory:
            directory = Path(directory)
            log = directory / "invocations.jsonl"
            fake_go = directory / "go"
            fake_go.write_text(
                "#!/usr/bin/env python3\nimport json, os, sys\n"
                "with open(os.environ['GO_INVOCATIONS'], 'a') as log:\n"
                "    log.write(json.dumps({'cwd': os.getcwd(), 'args': sys.argv[1:]}) + '\\n')\n",
                encoding="utf-8")
            fake_go.chmod(0o700)
            env = {**os.environ, "PATH": str(directory) + os.pathsep + os.environ["PATH"],
                   "GO_INVOCATIONS": str(log)}
            for arguments, pattern in [([], "^[a-z]"), (["^l2-large-string$"], "^l2-large-string$")]:
                with self.subTest(arguments=arguments):
                    log.write_text("", encoding="utf-8")
                    subprocess.run(["bash", str(ROOT / "scripts/run-conformance.sh"), *arguments],
                                   cwd=ROOT, env=env, check=True, capture_output=True, text=True)
                    invocations = [json.loads(line) for line in log.read_text(encoding="utf-8").splitlines()]
                    self.assertEqual([Path(call["cwd"]).resolve() for call in invocations],
                                     [(ROOT / relative).resolve() for _, relative, _ in LANGUAGES])
                    self.assertTrue(all(call["args"] == ["test", ".", "-v", "-count=1", "-run", pattern]
                                        for call in invocations))


if __name__ == "__main__":
    unittest.main()
