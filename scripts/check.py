#!/usr/bin/env python3
"""Run all module gates and retain the real outputs in .artifacts/check/."""

from __future__ import annotations

import argparse
import datetime
import functools
import json
import os
import platform
import re
import shutil
import signal
import subprocess
import time
from pathlib import Path
from typing import NamedTuple

ROOT = Path(__file__).resolve().parents[1]
ARTIFACTS = ROOT / ".artifacts/check"
FUZZ_TIMEOUT = 120


class FuzzTarget(NamedTuple):
    name: str
    package: str
    function: str
    count: int

    def command(self, version):
        # Time limits can race with coordinator shutdown (go.dev/issue/75804).
        match = re.fullmatch(r"go([0-9]+)\.([0-9]+)\.([0-9]+)", version)
        fixed = match and tuple(map(int, match.groups())) >= (1, 26, 12)
        budget = "3s" if fixed else f"{self.count}x"
        return [
            "go",
            "test",
            "-run=^$",
            f"-fuzz=^{self.function}$",
            f"-fuzztime={budget}",
            "-parallel=2",
            "./" + self.package,
        ]


# Rounded from three-second runs with two workers. Keep report names stable.
FUZZ_TARGETS = (
    FuzzTarget("kvp", "kvp", "FuzzParse", 35_000),
    FuzzTarget("wms", "wms", "FuzzParse", 85_000),
    FuzzTarget("wmts", "wmts", "FuzzParse", 65_000),
    FuzzTarget("common", "common", "FuzzParse", 25_000),
    FuzzTarget("cql2", "cql2", "FuzzParse", 30_000),
    FuzzTarget("maps", "maps", "FuzzParse", 30_000),
    FuzzTarget("coverages", "coverages", "FuzzParse", 75_000),
    FuzzTarget("wmts-rest", "wmts", "FuzzRESTMatch", 60_000),
    FuzzTarget("features", "features", "FuzzFeature", 60_000),
    FuzzTarget("processes", "processes", "FuzzDecode", 20_000),
    FuzzTarget("internal-jsonutil", "internal/jsonutil", "FuzzStringBudget", 60_000),
    FuzzTarget("features-query", "features", "FuzzParseQuery", 100_000),
)


def run_fuzz(command, directory, output):
    # The outer deadline covers compilation, workers and minimization too.
    with subprocess.Popen(
        command,
        cwd=directory,
        stdout=output,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    ) as process:
        try:
            return process.wait(timeout=FUZZ_TIMEOUT), False
        except (subprocess.TimeoutExpired, KeyboardInterrupt) as error:
            try:
                if os.name == "posix":
                    os.killpg(process.pid, signal.SIGKILL)
                else:
                    process.kill()
            except ProcessLookupError:
                pass
            if isinstance(error, KeyboardInterrupt):
                raise
            print(f"\nFuzz command exceeded {FUZZ_TIMEOUT}s", file=output)
            return 124, True


def save_samples(corpus, before):
    saved = []
    for sample in sorted(set(corpus.glob("*")) - before):
        if sample.is_symlink() or not sample.is_file():
            continue
        relative = sample.relative_to(ROOT)
        destination = ARTIFACTS / "corpus" / relative
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(sample, destination)
        saved.append(str(relative))
    return saved


def run_gate(report, name, command, directory=ROOT, env=None, *, target=None):
    started = time.monotonic()
    log = ARTIFACTS / f"{name}.log"
    with log.open("w") as output:
        if target is not None:
            corpus = directory / target.package / "testdata/fuzz" / target.function
            before = set(corpus.glob("*"))
            code, timed_out = run_fuzz(command, directory, output)
        else:
            code = subprocess.run(
                command, cwd=directory, env=env, stdout=output, stderr=subprocess.STDOUT
            ).returncode
    gate = {
        "name": name,
        "command": command,
        "directory": str(directory.relative_to(ROOT)),
        "exit_code": code,
        "seconds": round(time.monotonic() - started, 3),
        "log": str(log.relative_to(ROOT)),
    }
    if target is not None:
        counts = re.findall(
            r"^fuzz: elapsed: .*?execs: ([0-9]+)",
            log.read_text(errors="replace"),
            re.MULTILINE,
        )
        gate.update(
            timeout_seconds=FUZZ_TIMEOUT,
            timed_out=timed_out,
            fuzz_executions=int(counts[-1]) if counts else None,
            samples=[],
        )
        if code:
            try:
                gate["samples"] = save_samples(corpus, before)
            except OSError as error:
                # A copy error must not hide the original failure or its exit code.
                gate["sample_error"] = str(error)
                print(f"Could not save fuzz input: {error}", flush=True)
    if name.startswith("test-"):
        events = []
        for line in log.read_text().splitlines():
            try:
                events.append(json.loads(line))
            except json.JSONDecodeError:
                continue
        gate["passed_test_events"] = sum(
            event.get("Action") == "pass" and "Test" in event for event in events
        )
    report["gates"].append(gate)
    report["finished_at"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
    (ARTIFACTS / "report.json").write_text(json.dumps(report, indent=2) + "\n")
    print(("PASS " if code == 0 else "FAIL ") + name, flush=True)
    if code:
        print(log.read_text(errors="replace"))
        raise SystemExit(code)


def workspace_modules() -> list[Path]:
    active = subprocess.check_output(
        ["go", "env", "GOWORK"], cwd=ROOT, text=True
    ).strip()
    if Path(active).resolve() != ROOT / "go.work":
        raise SystemExit("Expected repository workspace go.work; check GOWORK.")
    listed = subprocess.check_output(
        ["go", "list", "-m", "-f", "{{.Dir}}"], cwd=ROOT, text=True
    ).splitlines()
    modules = [Path(item).resolve() for item in listed if item]
    required = {ROOT, ROOT / "examples/fiber3", ROOT / "examples/gin"}
    if set(modules) != required:
        raise SystemExit("Expected workspace modules for core, Fiber and Gin.")
    return modules


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument(
        "--test-only", action="store_true", help="Test all workspace modules."
    )
    mode.add_argument(
        "--consumers",
        action="store_true",
        help="Also test a clean independent consumer.",
    )
    args = parser.parse_args()
    if args.test_only:
        for directory in workspace_modules():
            subprocess.run(["go", "test", "./..."], cwd=directory, check=True)
        return
    ARTIFACTS.mkdir(parents=True, exist_ok=True)
    report = {
        "started_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "platform": platform.platform(),
        "gates": [],
    }
    try:
        modules = workspace_modules()
    except (SystemExit, OSError, subprocess.CalledProcessError) as error:
        message = f"Repository workspace preflight failed: {error}"
        log = ARTIFACTS / "workspace.log"
        log.write_text(message + "\n")
        report["gates"].append(
            {
                "name": "workspace",
                "exit_code": 1,
                "log": str(log.relative_to(ROOT)),
            }
        )
        report["finished_at"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
        (ARTIFACTS / "report.json").write_text(json.dumps(report, indent=2) + "\n")
        raise SystemExit(str(error)) from error

    report["go"] = subprocess.check_output(["go", "version"], text=True).strip()
    report["analysis_toolchain"] = subprocess.check_output(
        ["go", "env", "GOVERSION"], text=True
    ).strip()

    run = functools.partial(run_gate, report)
    run("format", ["python3", "scripts/format.py", "--check"])
    run("check-runner", ["python3", "scripts/check_test.py"])
    run("go-style", ["go", "run", "scripts/check_go.go"])
    run("compatibility", ["python3", "scripts/compatibility.py"])
    run(
        "cite-runner",
        [
            "python3",
            "-m",
            "unittest",
            "discover",
            "-s",
            "test/citefeatures",
            "-p",
            "*_test.py",
        ],
    )
    for directory in modules:
        relative = directory.relative_to(ROOT)
        name = "core" if directory == ROOT else str(relative).replace("/", "-")
        staticcheck = os.environ.get(
            "STATICCHECK", str(ROOT / ".artifacts/tools/staticcheck")
        )
        if not Path(staticcheck).is_file():
            raise SystemExit("Missing staticcheck; run make tools first.")
        run("staticcheck-" + name, [staticcheck, "./..."], directory)
        run("vet-" + name, ["go", "vet", "./..."], directory)
        run("test-" + name, ["go", "test", "-json", "-count=1", "./..."], directory)
        run("race-" + name, ["go", "test", "-race", "-count=1", "./..."], directory)
        build_dir = ARTIFACTS / "build" / name
        build_dir.mkdir(parents=True, exist_ok=True)
        run(
            "pure-go-" + name,
            ["go", "build", "-o", str(build_dir) + os.sep, "./..."],
            directory,
            dict(os.environ, CGO_ENABLED="0"),
        )
    for target in FUZZ_TARGETS:
        run(
            "fuzz-" + target.name,
            target.command(report["analysis_toolchain"]),
            target=target,
        )
    run("schema", ["python3", "scripts/validate_xml.py"])
    run("core-independent", ["go", "test", "./..."], env=dict(os.environ, GOWORK="off"))
    run(
        "benchmarks",
        [
            "go",
            "test",
            "-run=^$",
            "-bench=.",
            "-benchmem",
            "-benchtime=200ms",
            "./kvp",
            "./wms",
            "./wmts",
            "./response",
            "./server",
            "./api",
            "./features",
            "./cql2",
        ],
    )
    if args.consumers:
        run("consumers", ["python3", "scripts/test_consumers.py"])
    print(
        "All selected gates passed. Evidence: .artifacts/check/report.json", flush=True
    )


if __name__ == "__main__":
    main()
