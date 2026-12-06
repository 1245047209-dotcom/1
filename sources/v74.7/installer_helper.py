"""Stop only the selected Nexus installation before updating its files.

Setup may extract this standalone helper and run it using the old runtime.
"""
from __future__ import annotations

import argparse
import ctypes
from ctypes import wintypes
from pathlib import Path
import os
import time

BASE = Path(__file__).resolve().parent
user32 = ctypes.WinDLL("user32", use_last_error=True)
kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
kernel32.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
kernel32.OpenProcess.restype = wintypes.HANDLE
kernel32.QueryFullProcessImageNameW.argtypes = [wintypes.HANDLE, wintypes.DWORD, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)]
kernel32.QueryFullProcessImageNameW.restype = wintypes.BOOL
kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
kernel32.TerminateProcess.argtypes = [wintypes.HANDLE, wintypes.UINT]
kernel32.TerminateProcess.restype = wintypes.BOOL
user32.GetWindowThreadProcessId.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.DWORD)]
user32.PostMessageW.argtypes = [wintypes.HWND, wintypes.UINT, ctypes.c_size_t, ctypes.c_ssize_t]
user32.RegisterWindowMessageW.argtypes = [wintypes.LPCWSTR]
user32.RegisterWindowMessageW.restype = wintypes.UINT


class PROCESSENTRY32W(ctypes.Structure):
    _fields_ = [("dwSize", wintypes.DWORD), ("cntUsage", wintypes.DWORD),
                ("th32ProcessID", wintypes.DWORD), ("th32DefaultHeapID", ctypes.c_size_t),
                ("th32ModuleID", wintypes.DWORD), ("cntThreads", wintypes.DWORD),
                ("th32ParentProcessID", wintypes.DWORD), ("pcPriClassBase", wintypes.LONG),
                ("dwFlags", wintypes.DWORD), ("szExeFile", wintypes.WCHAR * 260)]


kernel32.CreateToolhelp32Snapshot.argtypes = [wintypes.DWORD, wintypes.DWORD]
kernel32.CreateToolhelp32Snapshot.restype = wintypes.HANDLE
kernel32.Process32FirstW.argtypes = [wintypes.HANDLE, ctypes.POINTER(PROCESSENTRY32W)]
kernel32.Process32FirstW.restype = wintypes.BOOL
kernel32.Process32NextW.argtypes = [wintypes.HANDLE, ctypes.POINTER(PROCESSENTRY32W)]
kernel32.Process32NextW.restype = wintypes.BOOL


def normalized(path):
    return os.path.normcase(os.path.realpath(path))


def executable(pid):
    handle = kernel32.OpenProcess(0x1000, False, pid)
    if not handle:
        return None
    try:
        text = ctypes.create_unicode_buffer(32768)
        length = wintypes.DWORD(len(text))
        if kernel32.QueryFullProcessImageNameW(handle, 0, text, ctypes.byref(length)):
            return normalized(text.value)
        return ""
    finally:
        kernel32.CloseHandle(handle)


def owned_executable(image, base):
    if not image:
        return False
    exact = (base / "runtime" / "python.exe", base / "runtime" / "pythonw.exe",
             base / "native" / "NexusNative.exe", base / "native" / "NexusWebView.exe",
             base / "native" / "NexusBackend.exe")
    return (image in {normalized(p) for p in exact}
            or (Path(image).name.lower() == "msedgewebview2.exe"
                and image.startswith(normalized(base / "runtime" / "WebView2") + os.sep)))


def processes(base):
    snapshot = kernel32.CreateToolhelp32Snapshot(2, 0)
    if snapshot == ctypes.c_void_p(-1).value:
        raise ctypes.WinError(ctypes.get_last_error())
    found = {}
    try:
        entry = PROCESSENTRY32W()
        entry.dwSize = ctypes.sizeof(entry)
        valid = kernel32.Process32FirstW(snapshot, ctypes.byref(entry))
        while valid:
            pid = int(entry.th32ProcessID)
            if pid != os.getpid():
                image = executable(pid)
                if owned_executable(image, base):
                    found[pid] = image
            valid = kernel32.Process32NextW(snapshot, ctypes.byref(entry))
    finally:
        kernel32.CloseHandle(snapshot)
    return found


def shutdown(base=BASE):
    base = Path(base).resolve()
    owned = processes(base)
    callback_type = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, ctypes.c_ssize_t)
    user32.EnumWindows.argtypes = [callback_type, ctypes.c_ssize_t]
    quit_message = user32.RegisterWindowMessageW("DeviceBatteryTray_Quit")

    @callback_type
    def close_window(hwnd, _):
        pid = wintypes.DWORD()
        user32.GetWindowThreadProcessId(hwnd, ctypes.byref(pid))
        if pid.value in owned and executable(pid.value) == owned[pid.value]:
            user32.PostMessageW(hwnd, quit_message, 0, 0)
            user32.PostMessageW(hwnd, 0x0010, 0, 0)  # WM_CLOSE
        return True

    user32.EnumWindows(close_window, 0)
    deadline = time.monotonic() + 4
    while processes(base) and time.monotonic() < deadline:
        time.sleep(.1)

    # Warm hidden frontends may consume WM_CLOSE. Recheck PID and exact image
    # using the opened handle before releasing only this installation's files.
    for pid, image in processes(base).items():
        handle = kernel32.OpenProcess(0x1001, False, pid)
        if not handle:
            continue
        try:
            current = ctypes.create_unicode_buffer(32768)
            length = wintypes.DWORD(len(current))
            if (kernel32.QueryFullProcessImageNameW(handle, 0, current, ctypes.byref(length))
                    and normalized(current.value) == image and owned_executable(image, base)):
                if not kernel32.TerminateProcess(handle, 0):
                    raise ctypes.WinError(ctypes.get_last_error())
        finally:
            kernel32.CloseHandle(handle)
    deadline = time.monotonic() + 6
    while processes(base):
        if time.monotonic() >= deadline:
            raise RuntimeError("请先退出此安装目录的 Nexus 主窗口和托盘，再重新安装。")
        time.sleep(0.1)


def remove_startup(base=BASE):
    import sys
    sys.path.insert(0, str(base))
    import win_shell
    path = Path(win_shell.startup_dir()) / "电量托盘.lnk"
    link = win_shell.read_shortcut(str(path))
    target = normalized(link.get("target", "")) if link.get("target") else ""
    if target in {normalized(base / "runtime" / "pythonw.exe"), normalized(base / "native" / "NexusBackend.exe")}:
        win_shell.remove_shortcut(str(path))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--base-dir", type=Path, default=BASE)
    parser.add_argument("--uninstall", action="store_true")
    args = parser.parse_args()
    base = args.base_dir.resolve()
    shutdown(base)
    if args.uninstall:
        remove_startup(base)
