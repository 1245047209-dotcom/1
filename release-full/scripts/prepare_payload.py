"""Build clean, self-contained payloads and reproducible source archives."""
from pathlib import Path
import hashlib
import json
import shutil
import sys
import zipfile

base = Path(sys.argv[1]).resolve()
mode = sys.argv[2] if len(sys.argv) > 2 else 'clean'

def remove_tree(path):
    target = path.resolve()
    if target == base or not target.is_relative_to(base):
        raise SystemExit('Refusing to remove a directory outside the payload: '+str(path))
    shutil.rmtree(path)

if mode in ('clean', '--runtime'):
    for item in sorted(base.rglob('*'), key=lambda p: len(p.parts), reverse=True):
        if item.is_dir() and item.name in ('node_modules', '__pycache__', 'site-packages', 'ensurepip', 'idlelib'):
            remove_tree(item)
        elif item.is_file() and item.suffix in ('.pyc', '.pyo', '.log', '.tmp', '.lock'):
            item.unlink()
    if mode == 'clean':
        for name in ('SOURCE_MANIFEST.json', 'tray_config.json', 'update_state.json', 'added_devices.json', 'battery_activity.json', 'battery_usage.json', 'low_battery_alert.json', 'tray_pid.txt'):
            (base / name).unlink(missing_ok=True)
    else:
        # Keep every runtime module used by the app. Only remove Python's
        # development regression fixtures and optional developer tools.
        for relative in ('Lib/test', 'Lib/tkinter/test', 'Lib/ctypes/test',
                         'Lib/unittest/test', 'Lib/lib2to3/tests'):
            path = base / relative
            if path.is_dir():
                remove_tree(path)
elif mode == '--manifest':
    files = {p.relative_to(base).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
             for p in sorted(base.rglob('*')) if p.is_file() and p.name != 'INSTALL_MANIFEST.json'}
    (base / 'INSTALL_MANIFEST.json').write_text(json.dumps({'version':'v74.7','files':files}, ensure_ascii=False, indent=2)+'\n', encoding='utf-8')
elif mode == '--source-zip':
    dist = Path(sys.argv[3])
    manifest = json.loads((base / 'SOURCE_MANIFEST.json').read_text(encoding='utf-8'))
    names = [*manifest['files'], 'SOURCE_MANIFEST.json']
    for name, expected in manifest['files'].items():
        if hashlib.sha256((base/name).read_bytes()).hexdigest() != expected:
            raise SystemExit('Source manifest mismatch: '+name)
    target = dist / 'Nexus-v74.7-source.zip'
    with zipfile.ZipFile(target, 'w', zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
        for name in names:
            archive.write(base/name, 'Nexus-v74.7-source/'+name)
    (dist / (target.name+'.sha256')).write_text(hashlib.sha256(target.read_bytes()).hexdigest()+'  '+target.name+'\n', encoding='utf-8')
