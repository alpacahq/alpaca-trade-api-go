import contextlib
import importlib.util
import io
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock


MODULE_PATH = Path(__file__).with_name("source_manifest.py")
SPEC = importlib.util.spec_from_file_location("generated_sdk_source_manifest", MODULE_PATH)
assert SPEC is not None and SPEC.loader is not None
source_manifest = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(source_manifest)


class SourceManifestTest(unittest.TestCase):
    def test_build_is_deterministic_and_sorted(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.create_fixture(root)
            first = source_manifest.build(root)
            second = source_manifest.build(root)
            self.assertEqual(first, second)
            self.assertLess(
                first.index(b'"cmd/alpaca-generated-client-conformance/internal/registry/spec-to-generated.json"'),
                first.index(b'"internal/generated/marketdata/target.go"'),
            )
            self.assertLess(
                first.index(b'"internal/generated/trading/target.go"'),
                first.index(b'"tools/generated-sdk/inventory/spec-to-generated.json"'),
            )
            self.assertNotIn(b'"go.mod"', first)
            self.assertNotIn(b'"go.sum"', first)

    def test_build_rejects_missing_root(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.create_fixture(root)
            self.remove_tree(root / source_manifest.ROOTS[0])
            with self.assertRaisesRegex(ValueError, "required source root"):
                source_manifest.build(root)

    def test_build_rejects_symlink(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.create_fixture(root)
            target = root / source_manifest.ROOTS[0] / "target.go"
            link = root / source_manifest.ROOTS[0] / "link.go"
            link.symlink_to(target)
            with self.assertRaisesRegex(ValueError, "does not allow symlinks"):
                source_manifest.build(root)

    def test_atomic_write_replaces_and_cleans_up_on_error(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            target = Path(temporary) / "source-manifest.json"
            source_manifest.atomic_write_bytes(target, b'{"status":"v1"}\n')
            self.assertEqual(target.read_bytes(), b'{"status":"v1"}\n')
            self.assertEqual(list(Path(temporary).glob("*.tmp")), [])
            with mock.patch.object(os, "replace", side_effect=OSError("disk full")):
                with self.assertRaises(OSError):
                    source_manifest.atomic_write_bytes(target, b'{"status":"v2"}\n')
            self.assertEqual(target.read_bytes(), b'{"status":"v1"}\n')
            self.assertEqual(list(Path(temporary).glob("*.tmp")), [])

    def test_stale_manifest_reports_update_command(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.create_fixture(root)
            stdout = io.StringIO()
            with mock.patch.object(sys, "argv", ["source_manifest.py", "--repo-root", str(root)]):
                with contextlib.redirect_stdout(stdout):
                    code = source_manifest.main()
            self.assertEqual(code, 1)
            self.assertIn("make generated-sdk-source-manifest-update", stdout.getvalue())

    def create_fixture(self, root: Path) -> None:
        for path in source_manifest.FILES:
            absolute = root / path
            absolute.parent.mkdir(parents=True, exist_ok=True)
            absolute.write_text(f"{path}\n", encoding="utf-8")
        for path in source_manifest.ROOTS:
            absolute = root / path
            absolute.mkdir(parents=True, exist_ok=True)
            (absolute / "target.go").write_text("package fixture\n", encoding="utf-8")

    def remove_tree(self, root: Path) -> None:
        for path in sorted(root.rglob("*"), reverse=True):
            if path.is_file() or path.is_symlink():
                path.unlink()
            else:
                path.rmdir()
        root.rmdir()


if __name__ == "__main__":
    unittest.main()
