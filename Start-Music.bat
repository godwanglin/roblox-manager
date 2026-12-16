@echo off
setlocal
rem Eclipse Music player. Run it on ONE machine only, otherwise the music bots log in twice.
cd /d "%~dp0music-bot"
if not exist node_modules (
  echo Memasang dependensi Eclipse Music...
  call npm ci --no-audit --no-fund || goto :fail
)
title Eclipse Music
echo Eclipse Music berjalan. Tutup jendela ini untuk mematikan bot musik.
node src\index.js
if errorlevel 1 goto :fail
goto :eof
:fail
echo.
echo Eclipse Music berhenti dengan error. Lihat pesan di atas.
pause
