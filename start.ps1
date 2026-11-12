# Fabryka Projektów – budowanie i uruchomienie (domyślnie http://127.0.0.1:47810)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

# adres z factory.local.env (ustawienia tego komputera) albo domyślny
$addr = $env:FACTORY_ADDR
if (-not $addr -and (Test-Path factory.local.env)) {
    $line = Get-Content factory.local.env -Encoding UTF8 | Where-Object { $_ -match '^\s*FACTORY_ADDR\s*=' } | Select-Object -First 1
    if ($line) { $addr = ($line -split '=', 2)[1].Trim().Trim('"', "'") }
}
if (-not $addr) { $addr = '127.0.0.1:47810' }

foreach ($tool in 'go', 'npm', 'git', 'claude') {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue) -and -not ($tool -eq 'claude' -and $env:FACTORY_CLAUDE_PATH)) {
        Write-Warning "Nie znaleziono '$tool' w PATH – zobacz wymagania w README.md"
    }
}

if (-not (Test-Path frontend/node_modules)) { Push-Location frontend; npm install; Pop-Location }
Push-Location frontend; npm run build; Pop-Location
Push-Location backend; go build -o factory.exe .; Pop-Location
Start-Process "http://$addr"
& ./backend/factory.exe -root . -addr $addr
