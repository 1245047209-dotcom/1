"""Retarget this installation's shortcuts without changing startup approval."""
from __future__ import annotations

import os
from pathlib import Path
import winreg

import win_shell

BASE = Path(__file__).resolve().parent
APPROVED = r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder"


def normalized(path):
    return os.path.normcase(os.path.realpath(path))


def owned_link(link, base):
    target = link.get("target")
    if not target:
        return False
    return normalized(target) in {
        normalized(base / "native" / "NexusBackend.exe"),
        normalized(base / "runtime" / "pythonw.exe"),
        normalized(base / "runtime" / "python.exe"),
    }


def approval_values():
    result = {}
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, APPROVED, 0, winreg.KEY_READ) as key:
            for name in ("电量托盘.lnk", "电量托盘"):
                try:
                    result[name] = winreg.QueryValueEx(key, name)
                except FileNotFoundError:
                    result[name] = None
    except FileNotFoundError:
        pass
    return result


def restore_approval(values):
    if not values:
        return
    with winreg.CreateKeyEx(winreg.HKEY_CURRENT_USER, APPROVED, 0, winreg.KEY_SET_VALUE) as key:
        for name, value in values.items():
            if value is None:
                try:
                    winreg.DeleteValue(key, name)
                except FileNotFoundError:
                    pass
            else:
                data, kind = value
                winreg.SetValueEx(key, name, 0, kind, data)


def retarget(link_path, arguments, base=BASE):
    link = win_shell.read_shortcut(str(link_path))
    if not owned_link(link, base):
        return False
    if not win_shell.create_shortcut(
        str(link_path), str(base / "runtime" / "pythonw.exe"), arguments=arguments,
        workdir=str(base), description="Nexus 外设电量中心",
        icon=str(base / "assets" / "nexus.ico"),
    ):
        raise RuntimeError(f"无法迁移 Nexus 快捷方式：{link_path}")
    return True


def migrate(base=BASE):
    base = Path(base).resolve()
    startup = Path(win_shell.startup_dir()) / "电量托盘.lnk"
    approvals = approval_values()
    try:
        retarget(startup, f'"{base / "tray_app.py"}"', base)
    finally:
        restore_approval(approvals)
    desktop = Path(win_shell.desktop_dir())
    entries = {
        "Nexus 外设电量中心.lnk": f'"{base / "my_devices.pyw"}"',
        "Nexus 快速打开.lnk": f'"{base / "my_devices.pyw"}" --keep-warm',
        "Nexus 电量托盘.lnk": f'"{base / "tray_app.py"}"',
        "检查 Nexus 更新.lnk": f'"{base / "my_devices.pyw"}" --check-updates',
    }
    for name, arguments in entries.items():
        retarget(desktop / name, arguments, base)


if __name__ == "__main__":
    migrate()
