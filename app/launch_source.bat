@echo off
setlocal
if not exist "%~dp0native\NexusBackend.exe" (
    echo NexusBackend.exe was not found. Run build_go_backend.ps1 first.
    pause
    exit /b 1
)
start "" "%~dp0native\NexusBackend.exe" %*
