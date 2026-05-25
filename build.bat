@echo off
chcp 65001 >nul 2>&1
title Phira-MP Build Script

echo ========================================
echo    Phira-MP Server Build Script
echo ========================================
echo.

:: Check Go environment
echo [INFO] Checking Go environment...
go version >nul 2>&1
if errorlevel 1 (
    echo [ERROR] Go not found. Please install Go and add it to PATH
    pause
    exit /b 1
)
echo [SUCCESS] Go environment OK
echo.

:: Set variables
set "OUTPUT_DIR=build"
set "OUTPUT_NAME=phira-mp-server.exe"
set "PORT=12346"

:: Clean operation
if "%~1"=="clean" (
    echo [INFO] Cleaning build directory...
    if exist "%OUTPUT_DIR%" (
        rmdir /s /q "%OUTPUT_DIR%"
        echo [SUCCESS] Build directory cleaned
    )
    pause
    exit /b 0
)

:: Create output directory
if not exist "%OUTPUT_DIR%" (
    mkdir "%OUTPUT_DIR%"
    echo [INFO] Created output directory: %OUTPUT_DIR%
)

echo [INFO] Starting build...
echo [INFO] Output file: %OUTPUT_DIR%\%OUTPUT_NAME%

:: Build
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

go build -ldflags "-s -w" -o "%OUTPUT_DIR%\%OUTPUT_NAME%" .\cmd\server\main.go
if errorlevel 1 (
    echo [ERROR] Build failed
    pause
    exit /b 1
)
echo [SUCCESS] Build successful!

:: Copy config file
echo [INFO] Copying config file...
if exist "server_config.yml" (
    copy /Y "server_config.yml" "%OUTPUT_DIR%\" >nul
    echo [SUCCESS] Copied server_config.yml
) else (
    echo [WARNING] server_config.yml not found
)

:: Show file info
for %%I in ("%OUTPUT_DIR%\%OUTPUT_NAME%") do (
    echo [INFO] Output file size: %%~zI bytes
)

echo.
echo ========================================
echo [SUCCESS] Build complete! Output directory: %CD%\%OUTPUT_DIR%
echo ========================================
echo.

:: Run server
if "%~1"=="run" (
    echo [INFO] Starting server (port: %PORT%)...
    echo ========================================
    echo.
    "%OUTPUT_DIR%\%OUTPUT_NAME%" -port %PORT%
    pause
)