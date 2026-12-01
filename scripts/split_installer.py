"""Emit the Windows payload parts and an immutable manifest for the bootstrap."""
import hashlib
from pathlib import Path
import sys


def main():
    installer, manifest, tag = sys.argv[1:]
    installer = Path(installer)
    manifest = Path(manifest)
    digest = hashlib.sha256()
    parts = []
    size = 0
    with installer.open("rb") as stream:
        while chunk := stream.read(2 * 1024 * 1024):
            name = f"Nexus-{tag}-part-{len(parts) + 1:02d}.bin"
            with installer.with_name(name).open("xb") as part:
                part.write(chunk)
            digest.update(chunk)
            size += len(chunk)
            parts.append((name, len(chunk), hashlib.sha256(chunk).hexdigest()))

    if not parts:
        raise SystemExit("Offline installer is empty")
    lines = [
        "const",
        f"  PartCount = {len(parts)};",
        f"  InstallerSize = {size};",
        f"  InstallerName = '{installer.name}';",
        f"  InstallerSHA256 = '{digest.hexdigest()}';",
        "",
        "procedure GetPart(Index: Integer; var Name, Hash: String; var Size: Integer);",
        "begin",
        "  case Index of",
    ]
    for index, (name, length, sha256) in enumerate(parts, start=1):
        lines.append(f"    {index}: begin Name := '{name}'; Hash := '{sha256}'; Size := {length}; end;")
    lines.extend(["  end;", "end;", ""])
    manifest.write_text("\n".join(lines), encoding="ascii")
    installer.with_suffix(".exe.sha256").write_text(
        f"{digest.hexdigest()}  {installer.name}\n", encoding="ascii"
    )
    print(f"Prepared {len(parts)} verified parts ({size} bytes)")


if __name__ == "__main__":
    main()
