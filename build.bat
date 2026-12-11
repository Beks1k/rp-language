@echo off
setlocal
cd /d "%~dp0"
echo === Building r+ (Go) ===

where go >nul 2>&1
if errorlevel 1 (echo [ERROR] Go not found. Install from https://go.dev/dl/ & goto :fail)

set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

findstr /c:"golang.org/x/sys" go.mod >nul 2>&1
if errorlevel 1 (
    echo Fetching golang.org/x/sys...
    go get golang.org/x/sys@latest
    if errorlevel 1 goto :fail
)

if exist dist rmdir /s /q dist
mkdir dist
if not exist cmd\install\payload mkdir cmd\install\payload

echo [1/6] Generating rplus.ico
go run ./cmd/mkico rplus.ico
if errorlevel 1 goto :fail

echo [2/6] Embedding icon (optional)
for /f "delims=" %%i in ('go env GOPATH') do set "PATH=%PATH%;%%i\bin"
where rsrc >nul 2>&1
if errorlevel 1 go install github.com/akavel/rsrc@latest
where rsrc >nul 2>&1
if errorlevel 1 (
    echo [WARN] rsrc unavailable - exes will have no icon
) else (
    for %%D in (rp install uninstall) do rsrc -ico rplus.ico -o cmd\%%D\rsrc.syso || echo [WARN] rsrc failed for %%D
)

echo [3/6] Building r+.exe
go build -trimpath -ldflags "-s -w" -o "dist\r+.exe" ./cmd/rp
if errorlevel 1 goto :fail

echo [4/6] Building Uninstall.exe
go build -trimpath -ldflags "-s -w" -o "dist\Uninstall.exe" ./cmd/uninstall
if errorlevel 1 goto :fail

echo [5/6] Building install.exe
copy /y "dist\r+.exe" cmd\install\payload\rplus_bin.exe >nul
copy /y "dist\Uninstall.exe" cmd\install\payload\uninstall_bin.exe >nul
copy /y rplus.ico cmd\install\payload\rplus.ico >nul
go build -trimpath -ldflags "-s -w" -o "dist\install.exe" ./cmd/install
if errorlevel 1 goto :fail

echo [6/6] Cleanup
del /q cmd\install\payload\rplus_bin.exe cmd\install\payload\uninstall_bin.exe cmd\install\payload\rplus.ico 2>nul
del /q rplus.ico 2>nul

echo.
echo Done:
dir /b dist
pause
exit /b 0

:fail
echo.
echo [BUILD FAILED]
pause
exit /b 1