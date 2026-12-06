#!/usr/bin/env python3
"""Fail when a Kestrel Tier A package is below the coverage gate.

Usage:
    go test ./... -coverpkg=./... -covermode=atomic -coverprofile=coverage.out
    python3 scripts/coverage_gate.py --profile coverage.out
"""

from __future__ import annotations

import argparse
import json
import os
import sys


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", default="coverage.out")
    parser.add_argument("--policy", default=os.path.join(os.path.dirname(__file__), "coverage_policy.json"))
    parser.add_argument("--tier-a-min", type=float, default=None)
    args = parser.parse_args()

    with open(args.policy, encoding="utf-8") as fh:
        policy = json.load(fh)
    modules = policy.get("modules") or []
    if len(modules) != 1:
        parser.error("policy must contain exactly one module")
    module = modules[0]
    module_path = module["module_path"]
    tier_a = module.get("tier_a") or []
    excludes = module.get("exclude") or []
    gate = args.tier_a_min
    if gate is None:
        gate = float((policy.get("policy") or {}).get("tier_a_target", 90))

    # A coverprofile written by a multi-package test run repeats the same
    # block once per test binary. Merge by block location, taking the maximum
    # hit count, before aggregating per package.
    blocks: dict[str, tuple[str, int, int]] = {}
    with open(args.profile, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith("mode:"):
                continue
            try:
                location, statements, count = line.rsplit(" ", 2)
                statements = int(statements)
                count = int(count)
            except ValueError:
                continue
            path = location.split(":", 1)[0]
            package = os.path.dirname(path)
            if not package.startswith(module_path):
                continue
            relative = package[len(module_path) :]
            if any(relative.startswith(prefix) for prefix in excludes):
                continue
            if not any(relative.startswith(prefix) for prefix in tier_a):
                continue
            previous = blocks.get(location)
            if previous is None or count > previous[2]:
                blocks[location] = (relative, statements, count)

    stats: dict[str, list[int]] = {}
    for relative, statements, count in blocks.values():
        entry = stats.setdefault(relative, [0, 0])
        entry[0] += statements
        if count > 0:
            entry[1] += statements

    if not stats:
        print("no Tier A coverage data in profile", file=sys.stderr)
        return 1

    failed = []
    for package, (total, covered) in sorted(stats.items()):
        pct = 100.0 if total == 0 else 100.0 * covered / total
        mark = "ok  " if pct >= gate else "FAIL"
        print(f"{mark} {pct:5.1f}%  {covered:5d}/{total:<5d}  {package}")
        if pct < gate:
            failed.append(package)

    if failed:
        print(f"\n{len(failed)} Tier A package(s) below {gate:g}%", file=sys.stderr)
        return 1
    print(f"\nall {len(stats)} Tier A packages are at or above {gate:g}%")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
