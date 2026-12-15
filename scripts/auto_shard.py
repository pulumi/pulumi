# Copyright 2026, Pulumi Corporation. All rights reserved.

"""Package-affine, timing-driven plans for a single Go module.

Each runner has a bounded number of package slots; Go schedules parallel tests
inside each invocation. The planner models both levels of concurrency. Splitting
is a heuristic, not an optimality claim.
"""

from dataclasses import dataclass, field
from datetime import datetime
import json
import math
from pathlib import Path
import statistics
import sys
from typing import Callable, Dict, Iterable, List, Optional


def percentile(values: List[float]) -> float:
    """Use a conservative recent observation without letting one outlier dominate."""
    return sorted(values)[math.ceil(0.85 * len(values)) - 1]


def seconds(value: str) -> float:
    return datetime.fromisoformat(value.replace("Z", "+00:00")).timestamp()


@dataclass
class History:
    packages: Dict[str, float] = field(default_factory=dict)
    tests: Dict[str, Dict[str, float]] = field(default_factory=dict)
    overhead: Dict[str, float] = field(default_factory=dict)
    parallel: Dict[str, set] = field(default_factory=dict)
    scale: Dict[str, float] = field(default_factory=dict)
    setup: Dict[str, float] = field(default_factory=dict)
    children: Dict[str, Dict[str, Dict[str, float]]] = field(default_factory=dict)
    own: Dict[str, Dict[str, float]] = field(default_factory=dict)


def read_history(reports: Iterable[Path], profile: str) -> History:
    """Read completed tests, keeping filtered/incomplete runs out of package costs.

    Legacy reports bootstrap estimates until context-labelled observations exist.
    Bad or interrupted reports must never prevent CI from scheduling current tests.
    """
    samples = {}
    parallel = {}
    for path in sorted(reports):
        try:
            manifest_path = path.with_suffix(".meta")
            manifest = (
                json.loads(manifest_path.read_text())
                if manifest_path.exists()
                else None
            )
            if manifest is not None and not isinstance(manifest, dict):
                raise ValueError("invalid invocation manifest")
            if manifest and (
                manifest["profile"] != profile or manifest["attempt"] != 1
            ):
                continue
            events = [
                json.loads(line)
                for line in path.read_text().splitlines()
                if line.strip()
            ]
            for event in events:
                if not isinstance(event, dict):
                    raise ValueError("invalid test event")
                if "Elapsed" in event and (
                    not math.isfinite(float(event["Elapsed"]))
                    or float(event["Elapsed"]) < 0
                ):
                    raise ValueError("invalid elapsed time")
            # Only completed packages calibrate execution/setup costs. Successful
            # individual tests remain useful even if another test fails or times
            # out; discarding them would leave an oversized package stuck whole.
            passed = {
                e["Package"]
                for e in events
                if e.get("Action") == "pass" and not e.get("Test")
            }
            starts, pauses, paused, finishes, durations = {}, {}, {}, {}, {}
            for event in events:
                package = event.get("Package")
                if not package:
                    continue
                test = event.get("Test", "")
                action = event.get("Action")
                if not test:
                    if action == "pass" and (not manifest or manifest["tests"] is None):
                        samples.setdefault(
                            ("package", package, "", bool(manifest)), []
                        ).append(float(event["Elapsed"]))
                    continue
                top = test.split("/")[0]
                key = (package, top)
                if "Time" in event:
                    time = seconds(event["Time"])
                    if test == top and action == "run":
                        starts[key] = time
                    if test == top and action == "pause":
                        pauses[key] = time
                        parallel.setdefault(package, set()).add(top)
                    if test == top and action == "cont" and key in pauses:
                        paused[key] = time - pauses[key]
                    if action in ("pass", "skip"):
                        finishes[key] = max(finishes.get(key, time), time)
                if test == top and action == "pass":
                    durations[key] = float(event["Elapsed"])
            # Parallel children share Go's slots with other parents. Parent wall
            # times alone therefore hide the benefit of moving parents apart.
            own = durations.copy()
            leaf_parallel = {
                (e.get("Package"), e.get("Test"))
                for e in events
                if e.get("Action") == "pause"
            }
            descendants = {}
            for event in events:
                name = event.get("Test", "")
                if "/" in name and event.get("Action") == "pass":
                    descendants.setdefault((event["Package"], name.split("/")[0]), {})[
                        name
                    ] = float(event["Elapsed"])
            children = {}
            for (package, test), leaves in descendants.items():
                if (package, test) not in own or not all(
                    name.count("/") == 1 and (package, name) in leaf_parallel
                    for name in leaves
                ):
                    continue
                children.setdefault(package, {})[test] = leaves
                samples.setdefault(("own", package, test, bool(manifest)), []).append(
                    own[package, test]
                )
                for name, duration in leaves.items():
                    samples.setdefault(
                        ("child", package, name, bool(manifest)), []
                    ).append(duration)
            for (package, test), duration in durations.items():
                key = (package, test)
                # Include parallel descendants, but exclude the parent's pause wait.
                if key in starts and key in finishes:
                    duration = max(
                        duration, finishes[key] - starts[key] - paused.get(key, 0)
                    )
                durations[key] = max(duration, 0.001)
                samples.setdefault(("test", package, test, bool(manifest)), []).append(
                    durations[key]
                )
            for package in passed:
                observed = {
                    test: duration
                    for (pkg, test), duration in durations.items()
                    if pkg == package
                }
                if observed:
                    raw = test_cost(
                        list(observed),
                        observed,
                        parallel.get(package, set()),
                        manifest.get("parallelism", 8) if manifest else 8,
                        children.get(package, {}),
                        {
                            test: duration
                            for (pkg, test), duration in own.items()
                            if pkg == package
                        },
                    )
                    elapsed = next(
                        e["Elapsed"]
                        for e in events
                        if e.get("Package") == package
                        and e.get("Action") == "pass"
                        and not e.get("Test")
                    )
                    if raw > 0:
                        samples.setdefault(
                            ("scale", package, "", bool(manifest)), []
                        ).append(min(1, elapsed / raw))
                        samples.setdefault(
                            ("setup", package, "", bool(manifest)), []
                        ).append(max(0, elapsed - raw))
            if manifest and manifest.get("returncode") == 0:
                # Invocation wall time includes compilation and TestMain. Subtract the
                # package's execution interval, never the sum of overlapping tests.
                elapsed = next(
                    (
                        e["Elapsed"]
                        for e in events
                        if e.get("Package") == manifest["package"]
                        and e.get("Action") == "pass"
                        and not e.get("Test")
                    ),
                    None,
                )
                if elapsed is not None:
                    samples.setdefault(
                        ("overhead", manifest["package"], "", True), []
                    ).append(max(0, manifest["wall_seconds"] - elapsed))
        except (
            ValueError,
            KeyError,
            TypeError,
            OSError,
            AttributeError,
            OverflowError,
        ) as error:
            print(f"Ignoring timing report {path}: {error}", file=sys.stderr)
    history = History(parallel=parallel)
    for kind, package, test, labelled in samples:
        if not labelled and (kind, package, test, True) in samples:
            continue
        values = [
            v
            for v in samples[kind, package, test, labelled]
            if math.isfinite(v) and v >= 0
        ]
        if not values:
            continue
        estimate = percentile(values)
        if kind == "package":
            history.packages[package] = estimate
        elif kind == "test":
            history.tests.setdefault(package, {})[test] = estimate
        elif kind == "overhead":
            history.overhead[package] = estimate
        elif kind == "scale":
            history.scale[package] = estimate
        elif kind == "setup":
            history.setup[package] = estimate
        elif kind == "own":
            history.own.setdefault(package, {})[test] = estimate
        elif kind == "child":
            history.children.setdefault(package, {}).setdefault(test.split("/")[0], {})[
                test
            ] = estimate
    return history


@dataclass
class Work:
    package: str
    tests: Optional[List[str]]
    seconds: float


def test_cost(
    names: List[str],
    durations: Dict[str, float],
    parallel: set,
    slots: int,
    children=None,
    own=None,
) -> float:
    children, own = children or {}, own or {}

    def schedule(costs):
        lanes = [0.0] * slots
        for cost in sorted(costs, reverse=True):
            lane = min(range(slots), key=lambda i: (lanes[i], i))
            lanes[lane] += cost
        return max(lanes)

    def leaves(name):
        return list(children[name].values()) if name in children else [durations[name]]

    serial = sum(
        own.get(name, 0) + schedule(leaves(name))
        if name in children
        else durations[name]
        for name in names
        if name not in parallel
    )
    parents = [name for name in names if name in parallel]
    startup = max((own.get(name, 0) for name in parents if name in children), default=0)
    return (
        serial + startup + schedule([cost for name in parents for cost in leaves(name)])
    )


def assign(work: List[Work], count: int, slots: int = 1) -> List[List[Work]]:
    buckets = [[] for _ in range(count)]
    loads = [[0.0] * slots for _ in range(count)]
    for item in sorted(work, key=lambda w: (-w.seconds, w.package, w.tests or [])):
        index = min(range(count), key=lambda i: (min(loads[i]), len(buckets[i]), i))
        buckets[index].append(item)
        lane = min(range(slots), key=lambda j: loads[index][j])
        loads[index][lane] += item.seconds
    return buckets


def makespan(buckets: List[List[Work]], slots: int = 1) -> float:
    finish = 0.0
    for bucket in buckets:
        lanes = [0.0] * slots
        for item in sorted(bucket, key=lambda w: -w.seconds):
            lane = min(range(slots), key=lambda i: lanes[i])
            lanes[lane] += item.seconds
        finish = max(finish, max(lanes))
    return finish


def coalesce(buckets: List[List[Work]]) -> List[List[Work]]:
    """Never run two fragments of the same package concurrently on one runner."""
    result = []
    for bucket in buckets:
        merged = {}
        for item in bucket:
            if item.package in merged:
                previous = merged[item.package]
                previous.tests = sorted(set(previous.tests + item.tests))
                # Conservative: merging can save setup, but cannot create extra lanes.
                previous.seconds += item.seconds
            else:
                merged[item.package] = Work(item.package, item.tests, item.seconds)
        result.append(sorted(merged.values(), key=lambda w: (-w.seconds, w.package)))
    return result


def plan(
    packages: Iterable[str],
    count: int,
    history: History,
    discover: Callable[[str], List[str]],
    parallelism: int = 8,
    package_parallelism: int = 1,
) -> List[List[Work]]:
    """Start whole, accepting only splits that reduce the global predicted tail.

    Discovery is lazy: cheap/unknown packages run unfiltered, so new tests are
    covered even without history. A split always enumerates the current checkout.
    """
    if count < 1 or parallelism < 1 or package_parallelism < 1:
        raise ValueError("runner count and parallelism must be positive")
    fallback = statistics.median(history.packages.values()) if history.packages else 1.0

    def execution_cost(package):
        if history.tests.get(package) and (
            package in history.scale or package not in history.packages
        ):
            durations = history.tests[package]
            return history.setup.get(package, 0) + history.scale.get(
                package, 1
            ) * test_cost(
                list(durations),
                durations,
                history.parallel.get(package, set()),
                parallelism,
                history.children.get(package, {}),
                history.own.get(package, {}),
            )
        return max(history.packages.get(package, fallback), 0.001)

    work = [
        Work(p, None, execution_cost(p) + history.overhead.get(p, 0))
        for p in sorted(set(packages))
    ]
    buckets = assign(work, count, package_parallelism)
    for whole in sorted(work.copy(), key=lambda w: (-w.seconds, w.package)):
        if (
            count == 1
            or whole.seconds < makespan(buckets, package_parallelism) / 2
            or whole.package not in history.tests
        ):
            continue
        names = sorted(set(discover(whole.package)))
        if len(names) < 2:
            continue
        known = history.tests[whole.package]
        default = statistics.median(known.values()) if known else 1.0
        durations = {name: max(known.get(name, default), 0.001) for name in names}
        parallel = history.parallel.get(whole.package, set())
        children, own = (
            history.children.get(whole.package, {}),
            history.own.get(whole.package, {}),
        )
        raw = max(
            test_cost(names, durations, parallel, parallelism, children, own), 0.001
        )
        # Preserve observed package cost while modelling the concurrency of subsets.
        execution = max(history.packages.get(whole.package, raw), 0.001)
        scale = history.scale.get(whole.package, min(1.0, execution / raw))
        setup = history.overhead.get(whole.package, 0) + history.setup.get(
            whole.package, max(0, execution - raw)
        )
        # Discovery can reveal new tests (or remove old ones). Compare splits
        # against the same current inventory, not the historical subset.
        whole.seconds = setup + scale * raw
        buckets = coalesce(assign(work, count, package_parallelism))
        best_work, best_buckets = work, buckets
        for splits in range(2, min(count, len(names)) + 1):
            groups = assign(
                [Work(name, None, durations[name]) for name in names], splits
            )
            fragments = []
            for group in groups:
                tests = sorted(item.package for item in group)
                cost = setup + scale * test_cost(
                    tests, durations, parallel, parallelism, children, own
                )
                fragments.append(Work(whole.package, tests, cost))
            candidate = [
                item for item in work if item.package != whole.package
            ] + fragments
            candidate_buckets = coalesce(assign(candidate, count, package_parallelism))
            # A small margin avoids split/merge churn driven by timing noise.
            if (
                makespan(candidate_buckets, package_parallelism)
                < makespan(best_buckets, package_parallelism) * 0.95
            ):
                best_work, best_buckets = candidate, candidate_buckets
        work, buckets = best_work, best_buckets
    return [bucket for bucket in buckets if bucket]
