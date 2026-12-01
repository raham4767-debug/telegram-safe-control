@echo off
REM Rebuild the exe from source on Windows (requires Go from https://go.dev/dl/)
set GOOS=windows
set GOARCH=amd64
go build -trimpath -o TelegramSafeControl.exe .
echo Done: TelegramSafeControl.exe
pause
