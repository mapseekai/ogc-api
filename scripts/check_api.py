#!/usr/bin/env python3
"""Compare the public Go packages of a published module with the checkout."""

import json
import os
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
APIDIFF = ROOT / ".artifacts/tools/apidiff"
MODULE = "github.com/mapseekai/ogc-api"
BASELINE = MODULE + "@v0.1.0-rc.1"


def main() -> None:
    if not APIDIFF.is_file():
        raise SystemExit("Missing apidiff; run make tools first.")
    env = dict(os.environ, GOWORK="off")
    release = json.loads(
        subprocess.check_output(
            ["go", "mod", "download", "-json", BASELINE], cwd=ROOT, env=env
        )
    )
    # Enumerate the baseline, not the candidate, so a removed package fails too.
    packages = subprocess.check_output(
        [
            "go",
            "list",
            "-mod=readonly",
            "-buildvcs=false",
            "-f",
            '{{if ne .Name "main"}}{{.ImportPath}}{{end}}',
            "./...",
        ],
        cwd=release["Dir"],
        env=env,
        text=True,
    ).split()
    checked = 0
    failures = []
    with tempfile.TemporaryDirectory(prefix="ogc-apidiff-") as temp:
        old = Path(temp) / "old.api"
        for package in packages:
            if "/internal/" in package or package.startswith(MODULE + "/examples/"):
                continue
            subprocess.run(
                [APIDIFF, "-w", old, package], cwd=release["Dir"], env=env, check=True
            )
            # apidiff exits successfully even when it prints incompatibilities.
            report = subprocess.check_output(
                [APIDIFF, "-incompatible", old, package], cwd=ROOT, env=env, text=True
            )
            if report.strip():
                failures.append(f"{package}\n{report}")
            checked += 1
    if not checked:
        raise SystemExit(f"No public packages found in {BASELINE}")
    if failures:
        raise SystemExit(f"API incompatible with {BASELINE}\n" + "\n".join(failures))
    print(f"PASS {checked} public packages compatible with {BASELINE}")


if __name__ == "__main__":
    main()
