"""Client for the local Nexus Windows Go worker."""
from __future__ import annotations

import atexit
import json
import os
from pathlib import Path
from queue import Empty, Queue
import subprocess
import threading
import time
from urllib.request import getproxies


_EXECUTABLE = Path(__file__).resolve().parent / "native" / "NexusBackend.exe"
_PROTOCOL = 1
_MAX_MESSAGE = 1 << 20
_NO_WINDOW = getattr(subprocess, "CREATE_NO_WINDOW", 0)


class BackendUnavailable(RuntimeError):
    """The optional worker could not process a request."""


class BackendError(RuntimeError):
    def __init__(self, message, code=None):
        super().__init__(message)
        self.code = code


def _encode(method, params):
    try:
        request = json.dumps({"protocol": _PROTOCOL, "method": method, "params": params},
                             ensure_ascii=False, allow_nan=False).encode("utf-8") + b"\n"
    except (TypeError, ValueError, UnicodeError) as exc:
        raise BackendUnavailable("Go 后端无法读取此请求") from exc
    if len(request) > _MAX_MESSAGE:
        raise BackendUnavailable("Go 后端请求过大")
    return request


def _decode(raw):
    if not raw or len(raw) > _MAX_MESSAGE:
        raise BackendUnavailable("Go 后端回复无效")
    try:
        reply = json.loads(raw)
    except (ValueError, UnicodeError) as exc:
        raise BackendUnavailable("Go 后端回复格式不正确") from exc
    if (not isinstance(reply, dict) or reply.get("protocol") != _PROTOCOL
            or type(reply.get("ok")) is not bool or reply.get("code") == "protocol"):
        raise BackendUnavailable("Go 后端协议版本不匹配")
    if not reply["ok"]:
        message = reply.get("error")
        if not isinstance(message, str) or not message:
            raise BackendUnavailable("Go 后端错误回复无效")
        raise BackendError(message, reply.get("code"))
    if "result" not in reply:
        raise BackendUnavailable("Go 后端缺少操作结果")
    return reply["result"]


def call(method, *, timeout, **params):
    if not _EXECUTABLE.is_file():
        raise BackendUnavailable("未找到 Go 后端")
    environment = None
    if method == "update.check":
        # On Windows urllib also recognizes manually configured system proxies.
        environment = os.environ.copy()
        for scheme, value in getproxies().items():
            if scheme in ("http", "https", "no"):
                environment.setdefault(scheme.upper() + "_PROXY", value)
    try:
        result = subprocess.run([str(_EXECUTABLE)], input=_encode(method, params),
                                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                timeout=timeout, creationflags=_NO_WINDOW, check=True, env=environment)
    except (OSError, subprocess.SubprocessError) as exc:
        raise BackendUnavailable("Go 后端无法运行") from exc
    return _decode(result.stdout)


def _read_replies(stream, replies):
    with stream:
        try:
            while line := stream.readline(_MAX_MESSAGE + 1):
                replies.put(line)
                if len(line) > _MAX_MESSAGE:
                    break
        except OSError:
            pass
        finally:
            replies.put(b"")


class _UsageWorker:
    """Reuse a worker for the panel's frequent, inexpensive projection requests."""

    def __init__(self):
        self._lock = threading.Lock()
        self._process = None
        self._replies = None
        self._retry_at = 0

    def _close(self):
        process, self._process = self._process, None
        if process is not None:
            try:
                process.stdin.close()
            except OSError:
                pass
            try:
                if process.poll() is None:
                    process.kill()
                process.wait(timeout=1)
            except (OSError, subprocess.SubprocessError):
                pass

    def close(self):
        with self._lock:
            self._close()

    def call(self, params):
        request = _encode("usage.calculate", params)
        with self._lock:
            if time.monotonic() < self._retry_at or not _EXECUTABLE.is_file():
                raise BackendUnavailable("Go 续航估算后端暂不可用")
            try:
                if self._process is None or self._process.poll() is not None:
                    self._close()
                    self._process = subprocess.Popen([str(_EXECUTABLE), "--stream"], stdin=subprocess.PIPE,
                                                     stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                                     creationflags=_NO_WINDOW)
                    self._replies = Queue()
                    threading.Thread(target=_read_replies, args=(self._process.stdout, self._replies),
                                     daemon=True).start()
                self._process.stdin.write(request)
                self._process.stdin.flush()
                return _decode(self._replies.get(timeout=1))
            except (OSError, Empty, BackendUnavailable) as exc:
                self._close()
                self._retry_at = time.monotonic() + 30
                raise BackendUnavailable("Go 续航估算后端暂不可用") from exc


_usage = _UsageWorker()
atexit.register(_usage.close)


def calculate_usage(**params):
    return _usage.call(params)
