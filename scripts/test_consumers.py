#!/usr/bin/env python3
"""Check the released dependencies of examples and consume the candidate core in isolation."""

import hashlib
import json
import os
import subprocess
import tempfile
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
VERSION = "v0.0.0"
SKIP = {".git", ".reference-cache", ".artifacts", ".codegraph", ".audit", "__pycache__"}
LOCAL = {
    "github.com/mapseekai/ogc-api": ROOT,
}


def main() -> None:
    with tempfile.TemporaryDirectory(prefix="ogc-consumer-") as temporary:
        temp = Path(temporary)
        check_standalone_modules(temp)
        proxy = temp / "proxy"
        for name, source in LOCAL.items():
            proxy_module(proxy, name, source)
        fallback = subprocess.check_output(["go", "env", "GOPROXY"], text=True).strip()
        env = dict(
            os.environ,
            GOWORK="off",
            GOPROXY=proxy.as_uri() + "," + fallback,
            GONOSUMDB="github.com/mapseekai/ogc-api*",
            CGO_ENABLED="0",
            GOMODCACHE=str(temp / "modcache"),
        )
        for name, modules, imports in [
            (
                "core",
                ["github.com/mapseekai/ogc-api"],
                [
                    "kvp",
                    "owscore",
                    "wms",
                    "wmts",
                    "wfs",
                    "wcs",
                    "server",
                    "response",
                    "exception",
                    "adaptertest",
                    "cql2",
                    "providertest",
                    "common",
                    "features",
                    "tiles",
                    "maps",
                    "coverages",
                    "processes",
                ],
            ),
        ]:
            consumer = temp / name
            consumer.mkdir()
            requirements = "\n".join(f"    {module} {VERSION}" for module in modules)
            (consumer / "go.mod").write_text(
                f"module example.test/ogc-{name}-consumer\n\ngo 1.25.0\n\nrequire (\n{requirements}\n)\n"
            )
            lines = "\n".join(
                f'    _ "github.com/mapseekai/ogc-api/{part}"' for part in imports
            )
            (consumer / "consumer_test.go").write_text(
                """package consumer

import (
    "context"
    "encoding/json"
    "io"
    "testing"

    "github.com/mapseekai/ogc-api/api"
"""
                + lines
                + """
)

func TestLandingPage(t *testing.T) {
    snapshot, err := api.NewSnapshot(api.Catalog{Title: "Consumer", BaseURL: "https://example.test"})
    if err != nil {
        t.Fatal(err)
    }
    engine, err := api.New(api.Config{Catalog: api.Static(snapshot)})
    if err != nil {
        t.Fatal(err)
    }
    plan, err := engine.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: "/"})
    if err != nil {
        t.Fatal(err)
    }
    body, err := io.ReadAll(plan.Body)
    if err := plan.Finish(int64(len(body)), err); err != nil {
        t.Fatal(err)
    }
    var page struct{ Title string }
    if err := json.Unmarshal(body, &page); err != nil {
        t.Fatal(err)
    }
    if plan.Status != 200 || page.Title != "Consumer" {
        t.Fatalf("unexpected response: %d %q", plan.Status, page.Title)
    }
}
"""
            )
            subprocess.run(
                ["go", "test", "-count=1", "-mod=mod", "./..."],
                cwd=consumer,
                env=env,
                check=True,
            )
            module_paths = subprocess.check_output(
                ["go", "list", "-mod=mod", "-m", "-f", "{{.Path}}", "all"],
                cwd=consumer,
                env=env,
                text=True,
            ).splitlines()
            expected = {f"example.test/ogc-{name}-consumer", *modules}
            if set(module_paths) != expected:
                raise SystemExit(f"Unexpected core dependencies: {module_paths}")
            module_dir = subprocess.check_output(
                ["go", "list", "-m", "-f", "{{.Dir}}", modules[0]],
                cwd=consumer,
                env=env,
                text=True,
            ).strip()
            check_distribution(Path(module_dir))
            denied = consumer / "example_import_test.go"
            denied.write_text(
                'package consumer\n\nimport _ "github.com/mapseekai/ogc-api/examples/internal/nethttp"\n'
            )
            try:
                result = subprocess.run(
                    ["go", "test", "-mod=mod", "./..."],
                    cwd=consumer,
                    env=env,
                    capture_output=True,
                    text=True,
                )
                output = result.stdout + result.stderr
                if result.returncode == 0 or "use of internal package" not in output:
                    raise SystemExit(
                        "Example-only import was not rejected as expected:\n" + output
                    )
            finally:
                denied.unlink()
            print(
                "PASS external consumers cannot import example-only HTTP glue",
                flush=True,
            )
            print(
                f"PASS independent {name} consumer (GOWORK=off, no replace directives)",
                flush=True,
            )


def check_distribution(module: Path) -> None:
    """Check the files that reached the consumer, including offline test data."""
    for name in (
        "LICENSE",
        "THIRD_PARTY_NOTICES.md",
        "LICENSES/OGC.txt",
        "LICENSES/WMS.txt",
        "LICENSES/W3C.txt",
        "docs/schemas.lock.json",
    ):
        path = module / name
        if (
            not path.is_file()
            or not path.stat().st_size
            or path.read_bytes() != (ROOT / name).read_bytes()
        ):
            raise SystemExit(f"Missing or changed distribution file: {name}")

    entries = json.loads((module / "docs/schemas.lock.json").read_text())["files"]
    pinned = {entry["path"]: entry["sha256"] for entry in entries}
    shipped = {
        path.relative_to(module).as_posix(): hashlib.sha256(
            path.read_bytes()
        ).hexdigest()
        for path in (module / "testdata/schemas").rglob("*")
        if path.is_file()
    }
    if len(pinned) != len(entries) or pinned != shipped:
        raise SystemExit("Module schemas differ from docs/schemas.lock.json")
    print(f"PASS distribution notices and {len(shipped)} pinned schemas", flush=True)


def check_standalone_modules(temp: Path) -> None:
    # Workspace replacements hide missing release checksums in the example modules.
    env = dict(os.environ, GOWORK="off")
    for module in [ROOT, ROOT / "examples/fiber3", ROOT / "examples/gin"]:
        subprocess.run(["go", "mod", "tidy", "-diff"], cwd=module, env=env, check=True)
        subprocess.run(["go", "mod", "verify"], cwd=module, env=env, check=True)
        if module == ROOT:
            continue
        subprocess.run(
            ["go", "build", "-mod=readonly", "-o", str(temp / module.name), "."],
            cwd=module,
            env=env,
            check=True,
        )
        subprocess.run(
            ["go", "test", "-count=1", "-mod=readonly", "./..."],
            cwd=module,
            env=env,
            check=True,
        )
        print("PASS standalone", module.relative_to(ROOT), flush=True)


def proxy_module(proxy: Path, name: str, source: Path) -> None:
    target = proxy / name / "@v"
    target.mkdir(parents=True)
    (target / "list").write_text(VERSION + "\n")
    (target / f"{VERSION}.mod").write_bytes((source / "go.mod").read_bytes())
    (target / f"{VERSION}.info").write_text(
        json.dumps(
            {
                "Version": VERSION,
                "Time": "2026-10-12T00:00:00Z",
            }
        )
    )
    with zipfile.ZipFile(
        target / f"{VERSION}.zip", "w", zipfile.ZIP_DEFLATED
    ) as archive:
        for current, dirs, files in os.walk(source):
            here = Path(current)
            dirs[:] = [
                d for d in dirs if d not in SKIP and not (here / d / "go.mod").exists()
            ]
            for filename in files:
                path = here / filename
                if (
                    filename in {"go.work", "go.work.sum", ".DS_Store"}
                    or path.is_symlink()
                    or not path.is_file()
                ):
                    continue
                archive.write(
                    path, f"{name}@{VERSION}/{path.relative_to(source).as_posix()}"
                )


if __name__ == "__main__":
    main()
