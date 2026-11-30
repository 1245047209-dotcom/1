"""Exercise the installed Go entry points with a Windows-only PATH."""
from ctypes import WINFUNCTYPE, WinDLL, byref, create_unicode_buffer, wintypes
import hashlib
import os
from pathlib import Path
import subprocess
import sys
import time


base = Path(sys.argv[1]).resolve()
backend = base / "native" / "NexusBackend.exe"
frontend = base / "native" / "NexusNative.exe"
identity = hashlib.sha256(str(base).lower().encode()).hexdigest()[:24]
env = dict(os.environ)
windows = Path(env["WINDIR"])
env["PATH"] = os.pathsep.join((str(windows / "System32"), str(windows)))

user = WinDLL("user32", use_last_error=True)
user.GetPropW.argtypes = (wintypes.HWND, wintypes.LPCWSTR)
user.GetPropW.restype = wintypes.HANDLE
user.FindWindowW.argtypes = (wintypes.LPCWSTR, wintypes.LPCWSTR)
user.FindWindowW.restype = wintypes.HWND
user.GetWindowThreadProcessId.argtypes = (wintypes.HWND, wintypes.LPDWORD)
user.GetWindowThreadProcessId.restype = wintypes.DWORD
callback_type = WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
user.EnumWindows.argtypes = (callback_type, wintypes.LPARAM)
user.EnumWindows.restype = wintypes.BOOL
kernel = WinDLL("kernel32", use_last_error=True)
kernel.OpenProcess.argtypes = (wintypes.DWORD, wintypes.BOOL, wintypes.DWORD)
kernel.OpenProcess.restype = wintypes.HANDLE
kernel.QueryFullProcessImageNameW.argtypes = (wintypes.HANDLE, wintypes.DWORD, wintypes.LPWSTR, wintypes.LPDWORD)
kernel.QueryFullProcessImageNameW.restype = wintypes.BOOL
kernel.CloseHandle.argtypes = (wintypes.HANDLE,)


def window_pid(hwnd):
    pid = wintypes.DWORD()
    if hwnd:
        user.GetWindowThreadProcessId(hwnd, byref(pid))
    return pid.value


def panel_pid():
    pid = 0

    @callback_type
    def match(hwnd, _):
        nonlocal pid
        if user.GetPropW(hwnd, "NexusGo.Panel." + identity):
            pid = window_pid(hwnd)
            return False
        return True

    user.EnumWindows(match, 0)
    return pid


def tray_pid():
    return window_pid(user.FindWindowW("NexusGoTray_" + identity, None))


def image(pid):
    handle = kernel.OpenProcess(0x1000, False, pid)
    if not handle:
        return None
    try:
        buffer = create_unicode_buffer(32768)
        size = wintypes.DWORD(len(buffer))
        if kernel.QueryFullProcessImageNameW(handle, 0, buffer, byref(size)):
            return Path(buffer.value)
    finally:
        kernel.CloseHandle(handle)
    return None


def wait_for(read, process):
    until = time.monotonic() + 25
    while time.monotonic() < until and process.poll() is None:
        if pid := read():
            return pid
        time.sleep(0.1)
    log = base / "nexus-backend.log"
    raise RuntimeError(log.read_text(encoding="utf-8") if log.exists() else f"Process {process.pid}: {process.poll()}")


def launch(*args):
    return subprocess.Popen([str(backend), *args], cwd=base, env=env, creationflags=subprocess.CREATE_NO_WINDOW)


if panel_pid() or tray_pid():
    raise SystemExit("Nexus startup smoke requires an idle test installation")
processes = []
try:
    panel = launch("--keep-warm")
    processes.append(panel)
    tray = launch("--tray")
    processes.append(tray)
    pid = wait_for(panel_pid, panel)
    assert image(pid) == frontend, "Expected the installed WPF executable"
    assert wait_for(tray_pid, tray) == tray.pid and image(tray.pid) == backend, "Expected the installed Go tray"
    with launch() as secondary:
        assert secondary.wait(timeout=10) == 0
    assert panel_pid() == pid, "Duplicate launch should activate the existing panel"
    with launch("--shutdown") as stop:
        assert stop.wait(timeout=18) == 0
    assert panel.wait(timeout=6) == tray.wait(timeout=6) == 0
    assert not panel_pid() and not tray_pid()
    print("Installed Go entry points opened, reactivated, and closed the WPF window and native tray")
finally:
    for process in processes:
        if process.poll() is None:
            process.kill()
            process.wait(timeout=5)
