"""Stage the Go/WPF payload and record every file's SHA-256."""
from pathlib import Path
import hashlib
import json
import shutil
import sys


root, baseline, payload, frontend, backend = (Path(value).resolve() for value in sys.argv[1:6])
payload.mkdir()
shutil.copytree(baseline / "assets", payload / "assets")
shutil.copytree(root / "app", payload, dirs_exist_ok=True)
for executable in (frontend, backend):
    shutil.copy2(executable, payload / "native" / executable.name)

version = (payload / "VERSION").read_text(encoding="utf-8-sig").strip()
release = json.loads((root / "release-input/release.json").read_text(encoding="utf-8"))
if version != release["tag"]:
    raise SystemExit("Payload VERSION mismatch")
if list(payload.glob("*.json")) or (payload / "runtime").exists():
    raise SystemExit("Runtime state or legacy runtime in staged payload")

files = {}
for path in sorted(payload.rglob("*")):
    if not path.is_file():
        continue
    if path.suffix.lower() in (".py", ".pyw", ".pyc", ".lock", ".tmp", ".log"):
        raise SystemExit(f"Unexpected payload file: {path}")
    files[path.relative_to(payload).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
(payload / "SOURCE_MANIFEST.json").write_text(
    json.dumps({"version": version, "files": files}, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
)
print(f"Prepared {version}: {len(files)} files")
