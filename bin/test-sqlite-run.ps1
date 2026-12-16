$ErrorActionPreference = 'Stop'
$repo = Join-Path $PSScriptRoot '..'
$data = Join-Path $env:TEMP 'new-api-sales-ui-check'
$exe = Join-Path $data 'gateway.exe'
New-Item -ItemType Directory -Path $data -Force | Out-Null

Push-Location $repo
try {
    if (-not (Test-Path 'web/dist/index.html')) {
        Push-Location web
        try {
            bun install --frozen-lockfile
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            bun run build
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        } finally {
            Pop-Location
        }
    }

    go build -o $exe .
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Remove-Item Env:SQL_DSN, Env:LOG_SQL_DSN, Env:REDIS_CONN_STRING -ErrorAction SilentlyContinue
    $env:SQLITE_PATH = Join-Path $data 'gateway.db'
    $env:HOST = '127.0.0.1'
    $env:PORT = '3100'
    $env:NODE_TYPE = 'master'

    # Keep the test service away from the repository's .env and data files.
    Set-Location $data
    Write-Host "Open http://127.0.0.1:$($env:PORT) (SQLite: $env:SQLITE_PATH)"
    & $exe --log-dir $data
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
