"""Verify upgrades in a disposable GitHub Actions Windows runner only."""
from pathlib import Path
import hashlib
import json
import os
import sys
import winreg

if os.environ.get('GITHUB_ACTIONS') != 'true':
    raise SystemExit('Upgrade fixtures run only on disposable Actions runners')
mode, directory = sys.argv[1:3]
base = Path(directory).resolve()
sys.path.insert(0, str(base))
import win_shell

startup = Path(win_shell.startup_dir()) / '电量托盘.lnk'
key = r'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder'
disabled = bytes([3]) + bytes(11)
expected = base.parent / (base.name+'.fixture.json')
states = {
    'added_devices.json': {'version':1,'selected':'fixture-device','view':'all','devices':[{'id':'fixture-device','instance_id':'USB\\VID_046D&PID_C547\\FIXTURE','model':'G304','manufacturer':'Logitech','hardware_id':'046D:C547','category':'鼠标','wireless':True,'transport':'usb','battery_supported':True,'description':'Go migration fixture','product_image':'assets/aula-f87-pro-product.png'}]},
    'tray_config.json': {'interval':120,'autostart':False,'low_battery_alert':False,'theme':'dark'},
    'battery_activity.json': {'upgrade_sentinel':True},
    'battery_usage.json': {'upgrade_sentinel':True},
    'update_state.json': {'auto_check':False,'ignored_tag':''},
    'low_battery_alert.json': {'version':1,'notified':True},
}
if mode == 'seed':
    for name, value in states.items():
        (base/name).write_text(json.dumps(value, ensure_ascii=False), encoding='utf-8')
    # The old Go release doesn't ship Python's win_shell, so the build driver
    # provides this fixture module through its PYTHONPATH.
    target = base/'runtime/pythonw.exe'
    arguments = '"'+str(base/'tray_app.py')+'"'
    if not target.exists():
        target = base/'native/NexusBackend.exe'
        arguments = '--tray'
    assert win_shell.create_shortcut(str(startup), str(target), arguments=arguments, workdir=str(base))
    with winreg.CreateKeyEx(winreg.HKEY_CURRENT_USER,key,0,winreg.KEY_SET_VALUE) as handle:
        winreg.SetValueEx(handle,startup.name,0,winreg.REG_BINARY,disabled)
    expected.write_text(json.dumps({name:hashlib.sha256((base/name).read_bytes()).hexdigest() for name in states}), encoding='utf-8')
elif mode == 'verify':
    assert (base/'VERSION').read_text(encoding='utf-8-sig').strip() == 'v74.7'
    assert not (base/'runtime/WebView2').exists(), 'Old private browser runtime was not removed'
    for name, digest in json.loads(expected.read_text()).items():
        assert hashlib.sha256((base/name).read_bytes()).hexdigest() == digest, 'User data overwritten: '+name
    manifest = json.loads((base/'INSTALL_MANIFEST.json').read_text(encoding='utf-8'))
    for name, digest in manifest['files'].items():
        assert hashlib.sha256((base/name).read_bytes()).hexdigest() == digest, 'Installed file mismatch: '+name
    link = win_shell.read_shortcut(str(startup))
    assert os.path.normcase(link['target']) == os.path.normcase(str(base/'runtime/pythonw.exe')), link
    assert str(base/'tray_app.py') in link['arguments'], link
    with winreg.OpenKey(winreg.HKEY_CURRENT_USER,key) as handle:
        assert winreg.QueryValueEx(handle,startup.name)[0] == disabled, 'Disabled startup was re-enabled'
    assert not any(name.startswith('runtime/WebView2/') for name in manifest['files']), 'Private browser unexpectedly bundled'
    print('Verified all installed file hashes, private browser cleanup, six user data files and disabled startup migration')
else:
    raise SystemExit('Unknown fixture mode')
