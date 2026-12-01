import importlib.util
import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock


MODULE_PATH = Path(__file__).with_name("registry_sync.py")
SPEC = importlib.util.spec_from_file_location("generated_sdk_registry_sync", MODULE_PATH)
assert SPEC is not None and SPEC.loader is not None
registry_sync = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(registry_sync)


class RegistrySyncTest(unittest.TestCase):
    SPEC_VERSIONS = {"trading": "2.0.1", "market_data": "1.1"}

    def test_check_accepts_exact_copy(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            canonical = self.canonical()
            self.write(root, registry_sync.CANONICAL, canonical)
            self.write(root, registry_sync.EMBEDDED, canonical)
            self.write_source(
                root,
                registry_sync.digest(canonical),
                registry_sync.registry_digest(canonical),
            )
            with mock.patch.object(
                registry_sync, "validate_registry", return_value=self.SPEC_VERSIONS
            ):
                registry_sync.check(root)

    def test_check_rejects_stale_copy(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.write(root, registry_sync.CANONICAL, self.canonical())
            self.write(root, registry_sync.EMBEDDED, b'{"schema_version": 2}\n')
            with mock.patch.object(
                registry_sync, "validate_registry", return_value=self.SPEC_VERSIONS
            ):
                with self.assertRaisesRegex(ValueError, "differs from canonical registry"):
                    registry_sync.check(root)

    def test_check_rejects_empty_canonical_registry(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.write(root, registry_sync.CANONICAL, b"")
            self.write(root, registry_sync.EMBEDDED, b"")
            with self.assertRaisesRegex(ValueError, "canonical registry is empty"):
                registry_sync.check(root)

    def test_update_copies_canonical_bytes_and_spec_versions(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            canonical = self.canonical()
            self.write(root, registry_sync.CANONICAL, canonical)
            self.write_source(
                root,
                "0" * 64,
                "0" * 64,
                trading_version="0.0.1",
                market_data_version="0.0.2",
            )
            with mock.patch.object(
                registry_sync, "validate_registry", return_value=self.SPEC_VERSIONS
            ):
                registry_sync.update(root)
            self.assertEqual((root / registry_sync.EMBEDDED).read_bytes(), canonical)
            source = (root / registry_sync.REGISTRY_SOURCE).read_text()
            self.assertIn(registry_sync.digest(canonical), source)
            self.assertIn(registry_sync.registry_digest(canonical), source)
            self.assertIn('TradingSpecVersion = "2.0.1"', source)
            self.assertIn('MarketDataSpecVersion = "1.1"', source)
            leftover = list((root / registry_sync.REGISTRY_SOURCE).parent.glob("*.tmp"))
            self.assertEqual(leftover, [])

    def test_check_rejects_stale_inventory_digest(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            canonical = self.canonical()
            self.write(root, registry_sync.CANONICAL, canonical)
            self.write(root, registry_sync.EMBEDDED, canonical)
            self.write_source(
                root,
                "0" * 64,
                registry_sync.registry_digest(canonical),
            )
            with mock.patch.object(
                registry_sync, "validate_registry", return_value=self.SPEC_VERSIONS
            ):
                with self.assertRaisesRegex(ValueError, "stale InventorySHA256"):
                    registry_sync.check(root)

    def test_check_rejects_stale_registry_digest(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            canonical = self.canonical()
            self.write(root, registry_sync.CANONICAL, canonical)
            self.write(root, registry_sync.EMBEDDED, canonical)
            self.write_source(root, registry_sync.digest(canonical), "0" * 64)
            with mock.patch.object(
                registry_sync, "validate_registry", return_value=self.SPEC_VERSIONS
            ):
                with self.assertRaisesRegex(ValueError, "stale RegistrySHA256"):
                    registry_sync.check(root)

    def test_check_rejects_stale_spec_versions(self) -> None:
        for field, kwargs, expected_msg in (
            ("trading", {"trading_version": "9.9.9"}, "stale TradingSpecVersion"),
            ("market_data", {"market_data_version": "9.9"}, "stale MarketDataSpecVersion"),
        ):
            with self.subTest(field=field):
                with tempfile.TemporaryDirectory() as temporary:
                    root = Path(temporary)
                    canonical = self.canonical()
                    self.write(root, registry_sync.CANONICAL, canonical)
                    self.write(root, registry_sync.EMBEDDED, canonical)
                    self.write_source(
                        root,
                        registry_sync.digest(canonical),
                        registry_sync.registry_digest(canonical),
                        **kwargs,
                    )
                    with mock.patch.object(
                        registry_sync,
                        "validate_registry",
                        return_value=self.SPEC_VERSIONS,
                    ):
                        with self.assertRaisesRegex(ValueError, expected_msg):
                            registry_sync.check(root)

    def test_atomic_write_cleans_up_temp_file_on_replace_failure(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            target = Path(temporary) / "target.txt"
            target.write_bytes(b"original")
            with mock.patch.object(os, "replace", side_effect=OSError("disk full")):
                with self.assertRaises(OSError):
                    registry_sync.atomic_write_bytes(target, b"replacement")
            self.assertEqual(target.read_bytes(), b"original")
            self.assertEqual(list(Path(temporary).glob("*.tmp")), [])

    def test_update_rejects_empty_canonical_registry(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.write(root, registry_sync.CANONICAL, b"")
            with self.assertRaisesRegex(ValueError, "canonical registry is empty"):
                registry_sync.update(root)

    def test_event_stream_is_derived_recursively(self) -> None:
        self.assertTrue(
            registry_sync.has_event_stream(
                {"200": {"content": {"text/event-stream": {"schema": {}}}}}
            )
        )
        self.assertFalse(
            registry_sync.has_event_stream(
                {"200": {"content": {"application/json": {"schema": {}}}}}
            )
        )

    @staticmethod
    def write(root: Path, path: Path, raw: bytes) -> None:
        absolute = root / path
        absolute.parent.mkdir(parents=True, exist_ok=True)
        absolute.write_bytes(raw)

    @staticmethod
    def write_source(
        root: Path,
        inventory_digest: str,
        registry_digest: str,
        trading_version: str = "2.0.1",
        market_data_version: str = "1.1",
    ) -> None:
        RegistrySyncTest.write(
            root,
            registry_sync.REGISTRY_SOURCE,
            (
                "package registry\nconst (\n"
                f'\tInventorySHA256 = "{inventory_digest}"\n'
                f'\tRegistrySHA256 = "{registry_digest}"\n'
                f'\tTradingSpecVersion = "{trading_version}"\n'
                f'\tMarketDataSpecVersion = "{market_data_version}"\n'
                ")\n"
            ).encode(),
        )

    @staticmethod
    def canonical() -> bytes:
        return b'{"schema_version": 1, "operations": []}\n'


if __name__ == "__main__":
    unittest.main()
