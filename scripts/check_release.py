"""Verify the tagged Go payload and every installed source/resource hash."""
from pathlib import Path
import hashlib
import json
import subprocess
import sys


payload = Path(sys.argv[1]).resolve()
expected = json.loads((Path(__file__).resolve().parent.parent / "release-input/release.json").read_text(encoding="utf-8"))["tag"]
manifest = json.loads((payload / "SOURCE_MANIFEST.json").read_text(encoding="utf-8"))
if (payload / "VERSION").read_text(encoding="utf-8-sig").strip() != expected or manifest["version"] != expected:
    raise SystemExit("Installed VERSION mismatch")
if (payload / "runtime").exists() or (payload / "my_devices.pyw").exists():
    raise SystemExit("Legacy Python payload remains in the installation")
for name, digest in manifest["files"].items():
    if hashlib.sha256((payload / name).read_bytes()).hexdigest() != digest:
        raise SystemExit(f"Installed content differs: {name}")
build = subprocess.check_output(["go", "version", "-m", str(payload / "native/NexusBackend.exe")], text=True)
if "nexus.local/backend/cmd/nexus" not in build or "GOARCH=amd64" not in build:
    raise SystemExit("Unexpected Go backend executable")
print(f"Verified installed {expected} manifest and Go executable")
