@echo off
rem cgr test kit for Windows: see run-tests.ps1 and README-windows.md
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0run-tests.ps1" %*
set code=%errorlevel%
echo.
pause
exit /b %code%
