@echo off
setlocal EnableDelayedExpansion

set "MACH_DIR=%~dp0"
set "MACH_CLI_BIN=%MACH_DIR%mach-cli.exe"
set "MACH_DESKTOP_BIN=%MACH_DIR%mach_desktop.exe"

if /I "%~1"=="-h" goto :help
if /I "%~1"=="--help" goto :help
if /I "%~1"=="--version" (
  echo Mach IDE
  exit /b 0
)

if not exist "%MACH_CLI_BIN%" (
  echo mach: engine binary not found at "%MACH_CLI_BIN%" >&2
  exit /b 1
)
if not exist "%MACH_DESKTOP_BIN%" (
  echo mach: desktop binary not found at "%MACH_DESKTOP_BIN%" >&2
  exit /b 1
)

set "WORKSPACE_DIR="
if not "%~1"=="" (
  if exist "%~1\*" (
    for %%I in ("%~1") do set "WORKSPACE_DIR=%%~fI"
  ) else if exist "%~1" (
    for %%I in ("%~1") do set "WORKSPACE_DIR=%%~dpI"
  ) else (
    echo mach: path does not exist: %~1 >&2
    exit /b 1
  )
)

set "RUNTIME_DIR=%TEMP%\mach"
if not exist "%RUNTIME_DIR%" mkdir "%RUNTIME_DIR%" >nul 2>&1

set "RAND_ID=%RANDOM%%RANDOM%"
set "MACH_SOCKET=%RUNTIME_DIR%\machd-%RAND_ID%.sock"
set "MACH_TOKEN=mach-%RAND_ID%-%RANDOM%"
if exist "%MACH_SOCKET%" del /f /q "%MACH_SOCKET%" >nul 2>&1

powershell -NoProfile -WindowStyle Hidden -Command ^
  "$p = Start-Process -FilePath '%MACH_CLI_BIN%' -ArgumentList @('serve','--socket','%MACH_SOCKET%','--token','%MACH_TOKEN%') -WindowStyle Hidden -PassThru; " ^
  "for ($i = 0; $i -lt 50; $i++) { if (Test-Path '%MACH_SOCKET%') { break }; if ($p.HasExited) { exit 1 }; Start-Sleep -Milliseconds 100 }; " ^
  "$env:MACH_SOCKET = '%MACH_SOCKET%'; " ^
  "$env:MACH_TOKEN = '%MACH_TOKEN%'; " ^
  "$env:MACH_CLI_BIN = '%MACH_CLI_BIN%'; " ^
  "if ('%WORKSPACE_DIR%' -ne '') { $env:MACH_WORKSPACE = '%WORKSPACE_DIR%'; Remove-Item Env:\MACH_SHOW_WELCOME -ErrorAction SilentlyContinue } else { Remove-Item Env:\MACH_WORKSPACE -ErrorAction SilentlyContinue; $env:MACH_SHOW_WELCOME = '1' }; " ^
  "try { $ui = Start-Process -FilePath '%MACH_DESKTOP_BIN%' -PassThru; $ui.WaitForExit() } finally { if ($p -and !$p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }; Remove-Item -Force -ErrorAction SilentlyContinue '%MACH_SOCKET%' }"
exit /b %ERRORLEVEL%

:help
echo Mach IDE
echo.
echo Usage:
echo   mach [workspace_dir]
echo.
echo Headless Engine CLI ^& MCP Server:
echo   mach-cli --help
exit /b 0
