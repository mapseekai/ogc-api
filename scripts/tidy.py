#!/usr/bin/env python3
"""Tidy each module against its declared dependencies, independent of go.work."""

import os
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def main() -> None:
    env = dict(os.environ, GOWORK="off")
    # A temporary local replace would drop the released core's go.sum entries.
    for module in [ROOT, ROOT / "examples/fiber3", ROOT / "examples/gin"]:
        subprocess.run(["go", "mod", "tidy"], cwd=module, env=env, check=True)
        print("Tidied", module.relative_to(ROOT), flush=True)


if __name__ == "__main__":
    main()
