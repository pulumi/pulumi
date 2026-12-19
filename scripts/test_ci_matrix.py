# Copyright 2026, Pulumi Corporation. All rights reserved.

"""Tests for timing-based CI partitioning and generated job commands."""

import importlib.util
import json
from pathlib import Path
import re
import sys
import tempfile
import unittest
from unittest.mock import patch

from ci_matrix import partition, read_timings

SPEC = importlib.util.spec_from_file_location(
    "get_job_matrix", Path(__file__).with_name("get-job-matrix.py")
)
matrix = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = matrix
SPEC.loader.exec_module(matrix)


class MatrixTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)

    def report(self, filename, events):
        path = self.root / filename
        path.write_text(
            "".join(json.dumps(event) + "\n" for event in events), encoding="utf-8"
        )
        return path

    def test_unrelated_reports_preserve_test_timings(self):
        durations = {"TestSlow": 100, "TestMedium": 30, "TestSmall": 20, "TestFast": 1}
        target = self.report(
            "target.json",
            [
                {
                    "Action": "pass",
                    "Package": "target",
                    "Test": name,
                    "Elapsed": elapsed,
                }
                for name, elapsed in durations.items()
            ],
        )
        other = self.report(
            "other.json",
            [
                {
                    "Action": "pass",
                    "Package": "other",
                    "Test": "TestSlow",
                    "Elapsed": 999,
                },
                {"Action": "pass", "Package": "other", "Elapsed": 999},
            ],
        )
        for reports in ([target], [other, target], [target, other]):
            with self.subTest(reports=reports):
                timings = read_timings(reports, "target")
                self.assertEqual(timings, durations)
                shards = partition(durations, 2, timings)
                self.assertEqual(
                    shards, [["TestSlow"], ["TestMedium", "TestSmall", "TestFast"]]
                )
                self.assertEqual(
                    [sum(timings[name] for name in shard) for shard in shards],
                    [100, 51],
                )

    def test_package_events_and_top_level_tests(self):
        report = self.report(
            "mixed.json",
            [
                {"Action": "start", "Package": "target"},
                {"Action": "run", "Package": "target", "Test": "TestParent"},
                {"Action": "output", "Package": "target", "Output": "hello"},
                {
                    "Action": "pass",
                    "Package": "target",
                    "Test": "TestParent/child",
                    "Elapsed": 10,
                },
                {
                    "Action": "pass",
                    "Package": "target",
                    "Test": "TestParent",
                    "Elapsed": 11,
                },
                {
                    "Action": "fail",
                    "Package": "target",
                    "Test": "TestFail",
                    "Elapsed": 2,
                },
                {
                    "Action": "skip",
                    "Package": "target",
                    "Test": "TestSkip",
                    "Elapsed": 0,
                },
                {"Action": "fail", "Package": "target", "Elapsed": 14},
                {"Action": "pass", "Package": "other", "Elapsed": 3},
            ],
        )
        self.assertEqual(read_timings([report]), {"target": 14, "other": 3})
        self.assertEqual(
            read_timings([report], "target"),
            {"TestParent": 11, "TestFail": 2, "TestSkip": 0},
        )
        self.assertEqual(read_timings([report], "absent"), {})

    def test_percentile_across_reports(self):
        reports = [
            self.report(
                f"{i}.json",
                [
                    {"Action": "pass", "Package": "target", "Elapsed": i},
                ],
            )
            for i in range(1, 21)
        ]
        self.assertEqual(read_timings(reports), {"target": 17})

    def test_missing_and_empty_history(self):
        self.assertEqual(read_timings(self.root.glob("*.json")), {})
        self.assertEqual(read_timings([self.report("empty.json", [])]), {})
        self.assertEqual(
            partition(["D", "C", "B", "A"], 2, {}), [["A", "C"], ["B", "D"]]
        )

    def test_partition_edge_cases(self):
        self.assertEqual(partition([], 3, {}), [])
        self.assertEqual(partition(["B", "A"], 4, {}), [["A"], ["B"]])
        self.assertEqual(partition(["B", "A"], 1, {}), [["A", "B"]])
        with self.assertRaises(ValueError):
            partition(["A"], 0, {})
        self.assertEqual(
            partition(["A", "B", "C", "D"], 2, {"A": 10}), [["A"], ["B", "C", "D"]]
        )

    def test_malformed_report_has_location(self):
        report = self.root / "broken.json"
        report.write_text("not json\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "broken.json:1"):
            read_timings([report])

    @patch.object(matrix, "read_timings", return_value={})
    def test_generated_test_commands(self, _read_timings):
        suites = matrix.make_test_suites(
            matrix.PartitionPackage("example/target", "tests/target", 2),
            ["TestB", "TestA", "TestC"],
            ["all"],
        )
        self.assertEqual(
            suites,
            [
                {
                    "name": "tests/target 1/2",
                    "command": 'GO_TEST_TAGS="all" PKGS="example/target" OPTS="-run ^(TestA|TestC)$" ./scripts/retry make gotestsum/tests/target',
                },
                {
                    "name": "tests/target 2/2",
                    "command": 'GO_TEST_TAGS="all" PKGS="example/target" OPTS="-run ^(TestB)$" ./scripts/retry make gotestsum/tests/target',
                },
            ],
        )
        self.assertIsNone(re.fullmatch("^(TestA|TestC)$", "TestAB"))
        self.assertEqual(
            matrix.make_test_suites(matrix.PartitionPackage("p", "p", 2), [], []), []
        )

    @patch.object(matrix, "read_timings", return_value={"a": 10, "b": 3, "c": 2})
    def test_generated_package_commands(self, _read_timings):
        suites = matrix.make_package_suites(
            ["c", "b", "a"], matrix.PartitionModule("pkg", 2), ["all"]
        )
        self.assertEqual(
            suites,
            [
                {
                    "name": "pkg 1/2",
                    "command": 'GO_TEST_TAGS="all" PKGS="a" ./scripts/retry make gotestsum/pkg',
                },
                {
                    "name": "pkg 2/2",
                    "command": 'GO_TEST_TAGS="all" PKGS="b c" ./scripts/retry make gotestsum/pkg',
                },
            ],
        )
        self.assertEqual(
            matrix.make_package_suites(["a"], matrix.PartitionModule("pkg", 1), [])[0][
                "name"
            ],
            "pkg",
        )
        self.assertEqual(
            matrix.make_package_suites([], matrix.PartitionModule("pkg", 1), []), []
        )


if __name__ == "__main__":
    unittest.main()
