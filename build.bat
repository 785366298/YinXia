@echo off
setlocal
cd /d "%~dp0" || exit /b 1
set "GOPROXY=off"
set "GOFLAGS=-buildvcs=false"
set "GOTOOLCHAIN=local"
set "GOENV=off"
set "GOCACHE=%CD%\.gocache"
set "GOPATH=%CD%\.gopath"
set "TEMP=%CD%\.tmp"
set "TMP=%TEMP%"
set "GOTMPDIR=%TEMP%"
set "APPDATA=%TEMP%\config"
if not exist "%TEMP%" mkdir "%TEMP%" || exit /b 1
if not exist rsrc_windows_amd64.syso (
  echo Missing rsrc_windows_amd64.syso
  exit /b 1
)
set "GOOS=windows"
set "GOARCH=amd64"
set "CGO_ENABLED=0"
go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
exit /b %errorlevel%
