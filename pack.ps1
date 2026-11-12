# Fabryka Projektów – spakowanie do przeniesienia na inny komputer.
# Użycie:  ./pack.ps1 [-Out <plik.zip>]
# Na nowym komputerze: rozpakuj w dowolnym miejscu i uruchom start.cmd.
# Pomijane są rzeczy odtwarzalne lub zależne od komputera: node_modules, .venv, cache, zbudowane pliki,
# factory.local.env. Historia rozmów orkiestratora jedzie w data/projects/<id>/sessions/.
param([string]$Out)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$name = Split-Path -Leaf $PSScriptRoot
$parent = Split-Path -Parent $PSScriptRoot
if (-not $Out) { $Out = Join-Path $parent ("{0}-{1}.zip" -f $name, (Get-Date -Format 'yyyyMMdd-HHmm')) }
$Out = [IO.Path]::GetFullPath($Out)

# 1. kopia bieżących sesji orkiestratora do data/ (serwer robi to też sam po każdej odpowiedzi)
$claudeProjects = if ($env:CLAUDE_CONFIG_DIR) { Join-Path $env:CLAUDE_CONFIG_DIR 'projects' } else { Join-Path $HOME '.claude\projects' }
foreach ($f in Get-ChildItem data\projects\*\state.json -ErrorAction SilentlyContinue) {
    $st = Get-Content $f -Raw -Encoding UTF8 | ConvertFrom-Json
    $sid = $st.project.orchSession
    if (-not $sid) { continue }
    $src = Get-ChildItem $claudeProjects -Recurse -Depth 1 -Filter "$sid.jsonl" -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $src) { Write-Warning "Brak lokalnej sesji orkiestratora projektu '$($st.project.name)' – po przeniesieniu wystartuje nowa (z notatek CLAUDE.md)."; continue }
    $dstDir = Join-Path $f.Directory.FullName 'sessions'
    New-Item -ItemType Directory -Force $dstDir | Out-Null
    Get-ChildItem $dstDir -Filter *.jsonl | Where-Object Name -ne "$sid.jsonl" | Remove-Item
    Copy-Item $src.FullName (Join-Path $dstDir "$sid.jsonl") -Force
    "sesja: $($st.project.name) -> $sid"
}

# 2. ostrzeżenie o niezacommitowanych zmianach w projektach (przenoszą się, ale warto wiedzieć)
foreach ($ws in Get-ChildItem workspaces -Directory -ErrorAction SilentlyContinue | Where-Object Name -ne '.worktrees') {
    if (Test-Path (Join-Path $ws.FullName '.git')) {
        $dirty = git -C $ws.FullName status --porcelain
        if ($dirty) { Write-Warning "workspaces/$($ws.Name): niezacommitowane zmiany ($(@($dirty).Count) plików)" }
    }
}
if (Get-NetTCPConnection -LocalPort 47810 -State Listen -ErrorAction SilentlyContinue) {
    Write-Warning 'Serwer Fabryki działa – jeśli agenci pracują, zatrzymaj go przed pakowaniem.'
}

# 3. archiwum (tar.exe z Windows 10+ tworzy zip)
$exclude = @('node_modules', '.venv', 'venv', '__pycache__', '.pytest_cache', '.ruff_cache', '.mypy_cache',
    'factory.local.env', "$name/backend/factory.exe", "$name/data/cache", "$name/frontend/dist", '*.zip', '*.7z')
$tarArgs = @('-a', '-c', '-f', $Out)
foreach ($e in $exclude) { $tarArgs += "--exclude=$e" }
$tarArgs += @('-C', $parent, $name)
& tar.exe @tarArgs
if ($LASTEXITCODE -ne 0) { throw "tar zakończył się kodem $LASTEXITCODE" }
"Gotowe: $Out ({0:N1} MB)" -f ((Get-Item $Out).Length / 1MB)
