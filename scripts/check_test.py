"""Regression tests for workspace checks, active fuzzing and failed gates."""

import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import check


class WorkspaceTest(unittest.TestCase):
    def test_module_enumeration(self):
        with tempfile.TemporaryDirectory(prefix="test workspace ") as tmp:
            root = Path(tmp).resolve()
            dirs = [root, root / "examples/fiber3", root / "examples/gin"]
            for directory in dirs[1:]:
                directory.mkdir(parents=True)
            (root / "go.work").touch()
            (root / "scripts").mkdir()
            (root / "scripts/check.py").write_bytes(
                (check.ROOT / "scripts/check.py").read_bytes()
            )
            go = root / "go"
            go.write_text(
                """#!/bin/sh
case "$1" in
    env) test "$2" = GOWORK && echo "$GOWORK" ;;
    list) printf '%s\\n' "$MODULES"; exit "$LIST_STATUS" ;;
    test) basename "$PWD"; test "$PWD" != "$FAIL_MODULE" ;;
    *) exit 2 ;;
esac
"""
            )
            go.chmod(0o755)
            modules = "\n".join(map(str, dirs))
            names = [directory.name for directory in dirs]
            workspace = str(root / "go.work")
            for name, active, listed, code, fail, expected in [
                ("disabled", "off", str(root), 0, "", []),
                ("wrong file", str(root / "other.work"), modules, 0, "", []),
                ("enumeration failure", workspace, modules, 1, "", []),
                ("no modules", workspace, "", 0, "", []),
                ("incomplete", workspace, str(root), 0, "", []),
                ("first failure", workspace, modules, 0, str(root), names[:1]),
                ("module failure", workspace, modules, 0, str(dirs[1]), names[:2]),
                ("success", workspace, modules, 0, "", names),
            ]:
                with self.subTest(name=name):
                    env = {
                        **os.environ,
                        "PATH": f"{root}{os.pathsep}{os.environ['PATH']}",
                        "MAKEFLAGS": "",
                        "GOWORK": active,
                        "MODULES": listed,
                        "LIST_STATUS": str(code),
                        "FAIL_MODULE": fail,
                    }
                    result = subprocess.run(
                        ["make", "-s", "-f", str(check.ROOT / "Makefile"), "test"],
                        cwd=root,
                        capture_output=True,
                        text=True,
                        env=env,
                    )
                    self.assertEqual(
                        result.returncode == 0, name == "success", result.stderr
                    )
                    self.assertEqual(result.stdout.splitlines(), expected)
                    if not expected:
                        report = root / ".artifacts/check/report.json"
                        if name != "disabled":
                            report.parent.mkdir(parents=True, exist_ok=True)
                            report.write_text('{"gates":[{"exit_code":0}]}')
                        full = subprocess.run(
                            [sys.executable, "scripts/check.py", "--consumers"],
                            cwd=root,
                            capture_output=True,
                            text=True,
                            env=env,
                        )
                        self.assertNotEqual(full.returncode, 0)
                        if not code:
                            self.assertRegex(full.stderr, r"^Expected .*workspace")
                        failure = json.loads(report.read_text())
                        self.assertEqual(len(failure["gates"]), 1)
                        gate = failure["gates"][0]
                        self.assertEqual(gate["name"], "workspace")
                        self.assertNotEqual(gate["exit_code"], 0)
                        self.assertIn("workspace", (root / gate["log"]).read_text())


class FuzzPolicyTest(unittest.TestCase):
    def test_toolchain_boundary(self):
        query = next(t for t in check.FUZZ_TARGETS if t.function == "FuzzParseQuery")
        for version, budget in [
            ("go1.25.14", "100000x"),
            ("go1.26.9", "100000x"),
            ("go1.26.11", "100000x"),
            ("go1.26.12", "3s"),
            ("go1.26.13", "3s"),
            ("go1.27.0", "3s"),
            ("go1.28.0", "3s"),
            ("go1.27rc1", "100000x"),
            ("devel go1.28", "100000x"),
            ("go1.27.0-custom", "100000x"),
            ("", "100000x"),
        ]:
            with self.subTest(version=version):
                self.assertIn("-fuzztime=" + budget, query.command(version))

    def test_all_active_targets(self):
        expected = {
            package: (package, "FuzzParse")
            for package in ("kvp", "wms", "wmts", "common", "cql2", "maps", "coverages")
        }
        expected.update(
            {
                "wmts-rest": ("wmts", "FuzzRESTMatch"),
                "features": ("features", "FuzzFeature"),
                "processes": ("processes", "FuzzDecode"),
                "internal-jsonutil": ("internal/jsonutil", "FuzzStringBudget"),
                "features-query": ("features", "FuzzParseQuery"),
            }
        )
        self.assertCountEqual((t.name for t in check.FUZZ_TARGETS), expected)
        for target in check.FUZZ_TARGETS:
            package, function = expected[target.name]
            self.assertGreater(target.count, 0)
            for version, budget in [
                ("go1.25.14", f"{target.count}x"),
                ("go1.26.12", "3s"),
            ]:
                with self.subTest(target=target.name, version=version):
                    self.assertEqual(
                        target.command(version),
                        [
                            "go",
                            "test",
                            "-run=^$",
                            f"-fuzz=^{function}$",
                            f"-fuzztime={budget}",
                            "-parallel=2",
                            "./" + package,
                        ],
                    )


class FuzzEvidenceTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.artifacts = self.root / ".artifacts/check"
        self.artifacts.mkdir(parents=True)
        self.target = check.FuzzTarget("fixture", "fixture", "FuzzValue", 1000)

    def failed_gate(self, command, code):
        report = {"gates": []}
        with (
            patch.multiple(check, ROOT=self.root, ARTIFACTS=self.artifacts),
            contextlib.redirect_stdout(io.StringIO()),
            self.assertRaises(SystemExit) as failure,
        ):
            check.run_gate(
                report, "fuzz-fixture", command, self.root, target=self.target
            )
        self.assertEqual(failure.exception.code, code)
        (gate,) = json.loads((self.artifacts / "report.json").read_text())["gates"]
        self.assertEqual(gate["exit_code"], code)
        self.assertEqual(gate["command"], command)
        return gate, (self.root / gate["log"]).read_text()

    def test_real_failure_keeps_new_input_and_original_log(self):
        (self.root / "go.mod").write_text(
            "module example.org/fuzzfixture\n\ngo 1.24.0\n"
        )
        package = self.root / "fixture"
        corpus = package / "testdata/fuzz/FuzzValue"
        corpus.mkdir(parents=True)
        (corpus / "seed").write_text("go test fuzz v1\nint(0)\n")
        (package / "value_test.go").write_text(
            """package fixture
import "testing"
func FuzzValue(f *testing.F) {
    f.Fuzz(func(t *testing.T, n int) {
        if n != 0 { t.Fatal("fixture assertion") }
    })
}
"""
        )
        with patch.dict(os.environ, GOWORK="off"):
            gate, log = self.failed_gate(self.target.command("go1.25.14"), 1)
        self.assertIn("fixture assertion", log)
        self.assertFalse(gate["timed_out"])
        (sample,) = gate["samples"]
        self.assertEqual((self.root / sample).parent, corpus)
        self.assertEqual(
            (self.artifacts / "corpus" / sample).read_bytes(),
            (self.root / sample).read_bytes(),
        )
        self.assertFalse(
            (self.artifacts / "corpus/fixture/testdata/fuzz/FuzzValue/seed").exists()
        )

    def test_deadline_message_does_not_mask_failure(self):
        script = """
print('fuzz: elapsed: 3s, execs: 12 (4/sec)')
print('fuzz: elapsed: 4s, execs: 30 (0/sec)')
print('context deadline exceeded')
raise SystemExit(7)
"""
        gate, log = self.failed_gate([sys.executable, "-c", script], 7)
        self.assertIn("context deadline exceeded", log)
        self.assertEqual(gate["fuzz_executions"], 30)
        self.assertFalse(gate["timed_out"])
        self.assertEqual(gate["samples"], [])

    def test_copy_error_preserves_exit_code(self):
        with patch.object(check, "save_samples", side_effect=OSError("copy failed")):
            gate, _ = self.failed_gate([sys.executable, "-c", "raise SystemExit(9)"], 9)
        self.assertEqual(gate["sample_error"], "copy failed")

    def test_outer_timeout(self):
        with patch.object(check, "FUZZ_TIMEOUT", 0.1):
            gate, log = self.failed_gate(
                [sys.executable, "-c", "import time; time.sleep(10)"], 124
            )
        self.assertIn("exceeded", log)
        self.assertTrue(gate["timed_out"])
        self.assertIsNone(gate["fuzz_executions"])


if __name__ == "__main__":
    unittest.main()
