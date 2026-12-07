# Deploy the dashboard to the VPS (ssh host "aidev", https://roblox-manager.devnuby.id).
# Builds the Linux backend + the web app here (the VPS Go is too old), uploads them,
# pulls the repo on the VPS and restarts the systemd service "roblox-manager".
# .env and data/ on the VPS are never overwritten.
#
#   powershell -ExecutionPolicy Bypass -File .\Deploy-VPS.ps1
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
$ssh = "$env:WINDIR\System32\OpenSSH\ssh.exe"
$scp = "$env:WINDIR\System32\OpenSSH\scp.exe"
$D = "/www/wwwroot/roblox-manager.devnuby.id"
$bin = Join-Path $env:TEMP "hihu-dashboard-linux"

Write-Host "[deploy] build web app"
Push-Location frontend
npm run build
if ($LASTEXITCODE) { throw "frontend build failed" }
Pop-Location

Write-Host "[deploy] build backend (linux/amd64)"
Push-Location backend
$env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o $bin .
$ok = $LASTEXITCODE
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
Pop-Location
if ($ok) { throw "backend build failed" }

Write-Host "[deploy] pull repo + upload"
& $ssh -o BatchMode=yes aidev "cd $D && git pull --ff-only && rm -rf frontend/dist.new && mkdir -p frontend/dist.new"
& $scp -q -o BatchMode=yes $bin "aidev:$D/backend/hihu-dashboard.new"
& $scp -q -o BatchMode=yes -r frontend/dist/* "aidev:$D/frontend/dist.new/"

# Upload Music needs these on the VPS; the deploy still works without them (the page says so).
try {
  $remote = 'for t in yt-dlp ffmpeg ffprobe; do echo "  $t=$(command -v "$t" || echo MISSING)"; done'
  $tools = & $ssh -o BatchMode=yes aidev $remote 2>&1
  Write-Host "[deploy] helper di VPS:"
  $tools | ForEach-Object { Write-Host $_ }
  if (($tools -join "`n") -match "MISSING") {
    Write-Host "[deploy] PERINGATAN: Upload Music butuh yt-dlp + ffmpeg. Jalankan di VPS: apt-get install -y ffmpeg"
  }
} catch {
  Write-Host "[deploy] (cek helper dilewati: $_)"
}

Write-Host "[deploy] swap + restart"
& $ssh -o BatchMode=yes aidev "cd $D && chmod 755 backend/hihu-dashboard.new && mv -f backend/hihu-dashboard.new backend/hihu-dashboard && rm -rf frontend/dist.old && mv frontend/dist frontend/dist.old && mv frontend/dist.new frontend/dist && rm -rf frontend/dist.old && systemctl restart roblox-manager && sleep 6 && systemctl is-active roblox-manager && curl -s -o /dev/null -w 'health %{http_code}\n' http://127.0.0.1:8787/api/health"
Write-Host "[deploy] done: https://roblox-manager.devnuby.id"
