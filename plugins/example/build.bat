@echo off
cd /d "%~dp0"
go build -o example_plugin.exe .\main.go
echo [OK] example_plugin.exe 构建完成
pause