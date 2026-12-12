
@echo off
setlocal
cd /d "%~dp0"

echo === Сборка r+ (Go) ===

where go >nul 2>&1
if errorlevel 1 (echo [ОШИБКА] Go не найден. Установите его с https://go.dev/dl/ & goto :fail)

set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

findstr /c:"golang.org/x/sys" go.mod >nul 2>&1
if errorlevel 1 (
    echo Загрузка golang.org/x/sys...
    go get golang.org/x/sys@latest
    if errorlevel 1 goto :fail
)

if exist dist rmdir /s /q dist
mkdir dist
if not exist cmd\install\payload mkdir cmd\install\payload

echo [1/6] Создание rplus.ico
go run ./cmd/mkico rplus.ico
if errorlevel 1 goto :fail

echo [2/6] Встраивание иконки (необязательно)
for /f "delims=" %%i in ('go env GOPATH') do set "PATH=%PATH%;%%i\bin"
where rsrc >nul 2>&1
if errorlevel 1 go install github.com/akavel/rsrc@latest
where rsrc >nul 2>&1
if errorlevel 1 (
    echo [ПРЕДУПРЕЖДЕНИЕ] rsrc недоступен — EXE-файлы будут без иконки
) else (
    for %%D in (rp install uninstall) do rsrc -ico rplus.ico -o cmd\%%D\rsrc.syso || echo [ПРЕДУПРЕЖДЕНИЕ] Не удалось встроить иконку для %%D
)

echo [3/6] Сборка r+.exe
go build -trimpath -ldflags "-s -w" -o "dist\r+.exe" ./cmd/rp
if errorlevel 1 goto :fail

echo [4/6] Сборка Uninstall.exe
go build -trimpath -ldflags "-s -w" -o "dist\Uninstall.exe" ./cmd/uninstall
if errorlevel 1 goto :fail

echo [5/6] Сборка install.exe
copy /y "dist\r+.exe" cmd\install\payload\rplus_bin.exe >nul
copy /y "dist\Uninstall.exe" cmd\install\payload\uninstall_bin.exe >nul
copy /y rplus.ico cmd\install\payload\rplus.ico >nul
go build -trimpath -ldflags "-s -w" -o "dist\install.exe" ./cmd/install
if errorlevel 1 goto :fail

echo [6/6] Очистка
del /q cmd\install\payload\rplus_bin.exe cmd\install\payload\uninstall_bin.exe cmd\install\payload\rplus.ico 2>nul
del /q rplus.ico 2>nul

echo.
echo Сборка завершена:
dir /b dist
pause
exit /b 0

:fail
echo.
echo [СБОЙ СБОРКИ]
pause
exit /b 1
