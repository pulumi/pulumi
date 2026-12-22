# Copyright 2026, Pulumi Corporation. All rights reserved.

"""Partition Go packages or top-level tests using gotestsum JSON timing reports."""

import json
import math
from pathlib import Path
from typing import Dict, Iterable, List, Optional


def read_timings(
    reports: Iterable[Path], package: Optional[str] = None
) -> Dict[str, float]:
    """Estimate durations using the 85th percentile, as gotestsum ci-matrix does."""
    samples: Dict[str, List[float]] = {}
    for report in reports:
        with report.open(encoding="utf-8") as stream:
            for line_number, line in enumerate(stream, 1):
                try:
                    event = json.loads(line)
                except ValueError as error:
                    raise ValueError(
                        f"{report}:{line_number}: invalid timing event"
                    ) from error
                if event.get("Action") not in ("pass", "fail", "skip"):
                    continue
                test = event.get("Test", "")
                if package is None:
                    if test:
                        continue
                    name = event.get("Package")
                else:
                    if event.get("Package") != package or not test or "/" in test:
                        continue
                    name = test
                if name and "Elapsed" in event:
                    samples.setdefault(name, []).append(event["Elapsed"])

    return {
        name: sorted(durations)[math.ceil(0.85 * len(durations)) - 1]
        for name, durations in samples.items()
    }


def partition(
    items: Iterable[str], count: int, timings: Dict[str, float]
) -> List[List[str]]:
    """Assign longest items first to the shortest shard, breaking ties by item count."""
    if count < 1:
        raise ValueError("partition count must be positive")
    buckets: List[List[str]] = [[] for _ in range(count)]
    totals = [0.0] * count
    # Package discovery returns a set; sort names to make equal-duration ties stable.
    for item in sorted(items, key=lambda name: (-timings.get(name, 0), name)):
        index = min(range(count), key=lambda i: (totals[i], len(buckets[i]), i))
        buckets[index].append(item)
        totals[index] += timings.get(item, 0)
    return [bucket for bucket in buckets if bucket]
