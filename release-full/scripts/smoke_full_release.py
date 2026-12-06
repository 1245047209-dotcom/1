"""Check the installed runtime and real React/WebView loading without hardware."""
from pathlib import Path
import json
import os
from queue import Queue, Empty
import subprocess
import sys
from threading import Thread
import time

base = Path(sys.argv[1]).resolve()
assert Path(sys.base_prefix).resolve() == base/'runtime', sys.base_prefix
assert not (base/'runtime/WebView2').exists(), 'Smoke test must use the system WebView2 runtime'
sys.path.insert(0,str(base))
import tkinter
import ssl
import saved_devices
import tray_common
assert tray_common.is_autostart_enabled() is False
# Load the older Go schema including its additional metadata.
devices, selected = saved_devices.DeviceStore(base/'added_devices.json').load()
assert len(devices)==1 and devices[0].battery_supported and selected=='fixture-device'
root=tkinter.Tk(); root.withdraw(); root.destroy()
environment=dict(os.environ)
environment['PATH']=os.pathsep.join((str(Path(environment['WINDIR'])/'System32'),environment['WINDIR']))
environment.pop('PYTHONHOME',None)
environment.pop('PYTHONPATH',None)
reply=subprocess.run([str(base/'native/NexusBackend.exe')],input=json.dumps({'protocol':1,'method':'ping','params':{}})+'\n',text=True,capture_output=True,timeout=10,env=environment,check=True)
assert json.loads(reply.stdout)['ok']
process=subprocess.Popen([str(base/'native/NexusWebView.exe'),'--backend-pid',str(os.getpid())],cwd=base,env=environment,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,encoding='utf-8',creationflags=subprocess.CREATE_NO_WINDOW)
messages=Queue()
def collect():
    for line in process.stdout:
        try: messages.put(json.loads(line))
        except ValueError: pass
Thread(target=collect,daemon=True).start()
try:
    deadline=time.monotonic()+45
    ready=False
    while time.monotonic()<deadline and process.poll() is None:
        try: msg=messages.get(timeout=.5)
        except Empty: continue
        if msg.get('action')=='webReady': ready=True; break
    assert ready, 'React/WebView did not become ready; exit='+str(process.poll())
    process.stdin.write('{"type":"close"}\n');process.stdin.flush()
    assert process.wait(timeout=12)==0
    print('Bundled Python/Tk, Go RPC and system Evergreen WebView2 loaded React; Windows-only PATH succeeded')
finally:
    if process.poll() is None: process.kill();process.wait(timeout=5)
    errors=process.stderr.read()
    if errors: print(errors)
