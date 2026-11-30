@echo off
setlocal
pushd "%~dp0go_backend" || exit /b 1
go test ./...
set "RESULT=%ERRORLEVEL%"
popd
pause
exit /b %RESULT%
