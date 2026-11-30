@echo off
start "" /wait "%~dp0native\NexusBackend.exe" --install-links
if errorlevel 1 (
    echo Failed to create the Nexus shortcuts. See nexus-backend.log.
    pause
)
