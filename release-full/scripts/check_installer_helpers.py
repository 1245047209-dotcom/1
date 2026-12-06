"""Side-effect-free checks for process ownership and upgrade shortcut migration."""
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

directory = Path(__file__).resolve()
source = directory.parents[2] / "sources" / "v74.7"
if not source.is_dir():
    source = directory.parents[1] / "source"
sys.path.insert(0, str(source))
import installer_helper as helper
import migrate_install as migration


class HelperTests(unittest.TestCase):
    def test_process_scope_includes_webview_and_excludes_neighbor_install(self):
        base = Path(r"C:\fixtures\Nexus")
        for child in (r"runtime\python.exe", r"runtime\pythonw.exe",
                      r"native\NexusBackend.exe", r"native\NexusNative.exe",
                      r"native\NexusWebView.exe", r"runtime\WebView2\msedgewebview2.exe"):
            self.assertTrue(helper.owned_executable(helper.normalized(base / child), base), child)
        for image in (r"C:\fixtures\Nexus-other\runtime\pythonw.exe",
                      r"C:\Windows\System32\pythonw.exe", r"C:\fixtures\Nexus\runtime\WebView2\other.exe"):
            self.assertFalse(helper.owned_executable(helper.normalized(image), base), image)

    def test_migration_keeps_disabled_startup_approval_without_enabling(self):
        base = Path(r"C:\fixtures\Nexus")
        disabled = {"电量托盘.lnk": (b"\x03" + bytes(range(1, 12)), 3), "电量托盘": None}
        calls = []
        def existing(path):
            if Path(path).name == "电量托盘.lnk":
                return {"target": str(base / "native" / "NexusBackend.exe"), "arguments": "--tray"}
            return {}
        with patch.object(migration.win_shell, "startup_dir", return_value=r"C:\fixtures\Startup"), \
             patch.object(migration.win_shell, "desktop_dir", return_value=r"C:\fixtures\Desktop"), \
             patch.object(migration.win_shell, "read_shortcut", side_effect=existing), \
             patch.object(migration.win_shell, "create_shortcut", side_effect=lambda *a, **kw: calls.append((a, kw)) or True), \
             patch.object(migration, "approval_values", return_value=disabled), \
             patch.object(migration, "restore_approval") as restore:
            migration.migrate(base)
        restore.assert_called_once_with(disabled)
        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0][0][1], str(base / "runtime" / "pythonw.exe"))
        self.assertEqual(calls[0][1]["arguments"], f'"{base / "tray_app.py"}"')

    def test_migration_does_not_create_disabled_or_missing_startup(self):
        with patch.object(migration.win_shell, "startup_dir", return_value=r"C:\fixtures\Startup"), \
             patch.object(migration.win_shell, "desktop_dir", return_value=r"C:\fixtures\Desktop"), \
             patch.object(migration.win_shell, "read_shortcut", return_value={}), \
             patch.object(migration.win_shell, "create_shortcut") as create, \
             patch.object(migration, "approval_values", return_value={}), \
             patch.object(migration, "restore_approval"):
            migration.migrate(Path(r"C:\fixtures\Nexus"))
        create.assert_not_called()

    def test_migration_preserves_other_installation_shortcuts(self):
        with patch.object(migration.win_shell, "read_shortcut", return_value={"target": r"C:\other\native\NexusBackend.exe"}), \
             patch.object(migration.win_shell, "create_shortcut") as create:
            self.assertFalse(migration.retarget(Path(r"C:\fixtures\Startup\电量托盘.lnk"), "--tray", Path(r"C:\fixtures\Nexus")))
        create.assert_not_called()


if __name__ == "__main__":
    unittest.main()
