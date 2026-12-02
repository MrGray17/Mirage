"""Regression checks for the real-client fixture, without impersonating a client."""
import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
import sys

sys.dont_write_bytecode = True

spec = importlib.util.spec_from_file_location("accept_client", Path(__file__).with_name("accept-client.py"))
accept_client = importlib.util.module_from_spec(spec)
spec.loader.exec_module(accept_client)


class AcceptanceWorkspaceTests(unittest.TestCase):
    def test_rejects_temp_parent(self):
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(RuntimeError, "overlaps"):
                accept_client.create_workspace(Path(directory))

    def test_actual_workspace_preview(self):
        binary = os.environ.get("MIRAGE_ACCEPTANCE_TEST_BINARY")
        if not binary:
            self.skipTest("set MIRAGE_ACCEPTANCE_TEST_BINARY to exercise the installed binary")
        # Use home just as the real operator harness does, outside /tmp.
        with tempfile.TemporaryDirectory(prefix="mirage-acceptance-test-", dir=Path.home()) as directory:
            root, workspace = accept_client.create_workspace(Path(directory))
            accept_client.preflight_workspace(binary, workspace)
            self.assertTrue(accept_client.check_files(workspace, accept_client.BEFORE))


if __name__ == "__main__":
    unittest.main()
