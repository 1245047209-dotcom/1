@echo off
start "" /wait "%~dp0native\NexusBackend.exe" --diagnose-v2d > "%~dp0F87ProV2D-diagnostic.json"
if errorlevel 1 echo See nexus-backend.log and F87ProV2D-diagnostic.json.
pause
