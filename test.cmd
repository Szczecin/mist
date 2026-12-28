@echo off
setlocal
cd /d "%~dp0"
if "%GOPROXY%"=="" set GOPROXY=https://goproxy.cn,direct
go vet -tags "with_utls with_clash_api" .
if errorlevel 1 exit /b 1
go test -tags "with_utls with_clash_api" -count=1 ./...
if errorlevel 1 exit /b 1
echo tests passed
