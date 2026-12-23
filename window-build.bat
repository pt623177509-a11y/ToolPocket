@echo off
setlocal EnableExtensions

cd /d "%~dp0"

set "GO_BIN=go"
where go >nul 2>&1
if errorlevel 1 (
    if exist "C:\Program Files\Go\bin\go.exe" (
        set "GO_BIN=C:\Program Files\Go\bin\go.exe"
    ) else (
        echo [ERROR] go command not found. Please install Go and add it to PATH.
        exit /b 1
    )
)

set "TARGET=%~1"
if "%TARGET%"=="" set "TARGET=toolpocket"

if not exist "build" mkdir "build"

if /i "%TARGET%"=="suite" set "TARGET=toolpocket"

if /i "%TARGET%"=="all" (
    for %%A in (toolpocket ignite vivaapi pdma history) do (
        call :build_one %%A
        if errorlevel 1 exit /b 1
    )
    echo.
    echo [OK] All Windows GUI binaries built in: %CD%\build
    exit /b 0
)

if /i "%TARGET%"=="toolpocket" goto :single
if /i "%TARGET%"=="ignite" goto :single
if /i "%TARGET%"=="vivaapi" goto :single
if /i "%TARGET%"=="pdma" goto :single
if /i "%TARGET%"=="history" goto :single

echo Usage: %~nx0 [toolpocket^|suite^|ignite^|vivaapi^|pdma^|history^|all]
echo Default target is toolpocket (outputs build\toolpocket.exe without console window).
exit /b 2

:single
call :build_one %TARGET%
if errorlevel 1 exit /b 1
echo.
echo [OK] Built: %CD%\build\%TARGET%.exe
exit /b 0

:build_one
set "APP=%~1"
set "ICON=assets\icons\%APP%.png"
set "NAME=%APP%"
if /i "%APP%"=="toolpocket" set "NAME=ToolPocket"
if /i "%APP%"=="ignite" set "NAME=Ignite"
if /i "%APP%"=="vivaapi" set "NAME=VivaAPI"
if /i "%APP%"=="pdma" set "NAME=Pdma"
if /i "%APP%"=="history" (
    set "ICON=assets\icons\claude-history.png"
    set "NAME=AI History"
)
set "RAW_EXE=build\%APP%.raw.exe"
set "OUT_EXE=build\%APP%.exe"
echo [BUILD] Building %APP%.exe (Windows GUI)...
"%GO_BIN%" build -ldflags "-H=windowsgui" -o "%RAW_EXE%" "./cmd/%APP%"
if errorlevel 1 (
    del /q "%RAW_EXE%" >nul 2>&1
    echo [ERROR] Failed to build %APP%.exe.
    exit /b 1
)
if exist "%ICON%" (
    echo [ICON] Embedding Windows icon from %ICON%...
    "%GO_BIN%" run ./scripts/winpatch -out "%OUT_EXE%" "%RAW_EXE%" "%ICON%" "%NAME%"
    if errorlevel 1 (
        del /q "%RAW_EXE%" >nul 2>&1
        echo [ERROR] Failed to embed Windows icon into %OUT_EXE%. If it is running, close it first and retry.
        exit /b 1
    )
    del /q "%RAW_EXE%" >nul 2>&1
) else (
    move /y "%RAW_EXE%" "%OUT_EXE%" >nul
    if errorlevel 1 (
        del /q "%RAW_EXE%" >nul 2>&1
        echo [ERROR] Failed to write %OUT_EXE%. If it is running, close it first and retry.
        exit /b 1
    )
)
exit /b 0
