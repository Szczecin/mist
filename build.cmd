@echo off
setlocal
cd /d "%~dp0"
if "%GOPROXY%"=="" set GOPROXY=https://goproxy.cn,direct
go build -tags "with_utls with_clash_api" -trimpath -ldflags "-H=windowsgui -s -w" -o mist.exe .
if errorlevel 1 exit /b 1
echo built %CD%\mist.exe
