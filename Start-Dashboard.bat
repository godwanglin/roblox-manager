@echo off
rem HIHU Dashboard: double-click to start. Builds what changed, starts the backend
rem (which also serves the web app), then opens the browser. Close the
rem "HIHU Dashboard" window to stop it.
setlocal
cd /d "%~dp0"
set "URL=http://127.0.0.1:8787"

rem already running -> just open the browser
powershell -NoProfile -Command "try { Invoke-WebRequest -UseBasicParsing '%URL%/api/health' -TimeoutSec 2 | Out-Null; exit 0 } catch { exit 1 }"
if not errorlevel 1 (
  start "" "%URL%"
  exit /b 0
)

rem frontend: rebuild only when the source is newer than frontend\dist
powershell -NoProfile -Command "$d='frontend\dist\index.html'; if (-not (Test-Path $d)) { exit 1 }; $t=(Get-Item $d).LastWriteTime; $n=Get-ChildItem 'frontend\src','frontend\index.html','frontend\vite.config.ts','frontend\package.json' -Recurse -File | Where-Object { $_.LastWriteTime -gt $t }; if ($n) { exit 1 } else { exit 0 }"
if errorlevel 1 (
  echo [HIHU] Building web app...
  pushd frontend
  if not exist node_modules call npm install
  call npm run build
  if errorlevel 1 (
    popd
    echo [HIHU] Web app build failed.
    pause
    exit /b 1
  )
  popd
)

rem backend: rebuild only when a .go file is newer than the exe
powershell -NoProfile -Command "$e='backend\hihu-dashboard.exe'; if (-not (Test-Path $e)) { exit 1 }; $t=(Get-Item $e).LastWriteTime; $n=Get-ChildItem 'backend' -Recurse -File -Include *.go,go.mod | Where-Object { $_.LastWriteTime -gt $t }; if ($n) { exit 1 } else { exit 0 }"
if errorlevel 1 (
  echo [HIHU] Building backend...
  pushd backend
  go build -o hihu-dashboard.exe .
  if errorlevel 1 (
    popd
    echo [HIHU] Backend build failed.
    pause
    exit /b 1
  )
  popd
)

rem start the server in its own minimized window (close that window = stop)
start "HIHU Dashboard" /min cmd /k "backend\hihu-dashboard.exe"

rem wait until it answers (max ~20 s), then open the browser
powershell -NoProfile -Command "for ($i=0; $i -lt 40; $i++) { try { Invoke-WebRequest -UseBasicParsing '%URL%/api/health' -TimeoutSec 1 | Out-Null; exit 0 } catch { Start-Sleep -Milliseconds 500 } }; exit 1"
if errorlevel 1 (
  echo [HIHU] The server did not start. Check the "HIHU Dashboard" window.
  pause
  exit /b 1
)
start "" "%URL%"
exit /b 0
