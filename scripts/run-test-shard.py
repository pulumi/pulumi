#!/usr/bin/env python3
# Copyright 2026, Pulumi Corporation. All rights reserved.

"""Execute a module shard, retaining results and failures from every invocation."""

import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
import json
import os
import re
import shutil
import subprocess
import time


def run_package(plan, original):
    item = dict(original)
    preparation_start = time.monotonic()
    if "scheduled_tests" in item:
        # Planning runs on Linux. Assign platform/version-specific tests to
        # exactly one fragment rather than silently omitting them.
        listing = subprocess.run(
            [
                "go",
                "test",
                "-tags",
                " ".join(plan["tags"]),
                "-list",
                "^(Test|Example|Fuzz)",
                item["package"],
            ],
            cwd=plan["module"],
            capture_output=True,
            text=True,
            check=False,
        )
        if listing.returncode:
            print(listing.stdout + listing.stderr)
            return 1
        current = {
            line
            for line in listing.stdout.splitlines()
            if line.startswith(("Test", "Example", "Fuzz")) and line.isidentifier()
        }
        item["tests"] = sorted(
            set(item["tests"]) | (current - set(item.pop("scheduled_tests")))
        )
    env = dict(os.environ)
    env.update(
        {
            "GO_TEST_TAGS": " ".join(plan["tags"]),
            "GO_TEST_PKG_PARALLELISM": "1",
            "PKGS": item["package"],
            "OPTS": ""
            if item["tests"] is None
            else "-run ^(" + "|".join(re.escape(t) for t in item["tests"]) + ")$",
            "PULUMI_TEST_PROFILE": plan["profile"],
            "PULUMI_TEST_SELECTION": json.dumps(item),
            "PULUMI_TEST_PREPARATION_SECONDS": str(
                time.monotonic() - preparation_start
            ),
        }
    )
    # Resolve PATH ourselves: Windows CreateProcess searches System32 before
    # PATH and otherwise picks the WSL launcher instead of Git Bash.
    bash = shutil.which("bash")
    if bash is None:
        raise FileNotFoundError("bash is required to run the test retry wrapper")
    result = subprocess.run(
        [bash, "./scripts/retry", "make", "gotestsum/" + plan["module"]], env=env, check=False
    )
    return int(result.returncode != 0)


def run(plan):
    # Each invocation uses -p=1; this pool owns package-level concurrency.
    with ThreadPoolExecutor(max_workers=plan.get("package_parallelism", 1)) as pool:
        results = list(pool.map(lambda item: run_package(plan, item), plan["work"]))
    return int(any(results))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", help="Base64-encoded JSON shard plan")
    args = parser.parse_args()
    return run(json.loads(base64.b64decode(args.plan)))


if __name__ == "__main__":
    raise SystemExit(main())
