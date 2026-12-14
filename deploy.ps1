<#
.SYNOPSIS
    Photobooth Cross-Environment Docker Deployment Script (Windows PowerShell)

.EXAMPLE
    .\deploy.ps1
    .\deploy.ps1 -EnvFile prod.properties
    .\deploy.ps1 -EnvFile prod.properties -NoBuild
    .\deploy.ps1 -EnvFile prod.properties -Status
    .\deploy.ps1 -EnvFile prod.properties -Down
#>
param(
    [string]$EnvFile = ".env",
    [switch]$NoBuild,
    [switch]$Down,
    [switch]$Status,
    [switch]$Logs
)

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $RootDir

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw "Docker is not installed or not in PATH."
}

function New-RandomHexSecret {
    $bytes = New-Object byte[] 32
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    return ($bytes | ForEach-Object { $_.ToString("x2") }) -join ""
}

if (-not (Test-Path $EnvFile)) {
    if (Test-Path ".env.example") {
        Copy-Item ".env.example" $EnvFile
        Write-Host "[deploy] Created $EnvFile from .env.example"
    } else {
        throw "$EnvFile not found and .env.example missing."
    }
}

$lines = Get-Content $EnvFile
function Set-OrGenerateSecret([string]$Key, [bool]$Required = $false) {
    $idx = -1
    $current = ""
    for ($i = 0; $i -lt $script:lines.Count; $i++) {
        if ($script:lines[$i] -match "^${Key}=(.*)$") {
            $idx = $i
            $current = $matches[1].Trim()
            break
        }
    }
    if ($idx -lt 0 -and -not $Required) {
        return $false
    }
    $needsGen = ($current -eq "") -or ($current.StartsWith("CHANGE_ME_")) -or
                ($current -eq "your_secure_password_here") -or
                ($current -eq "change_this_to_a_random_secret")
    if ($needsGen) {
        $val = New-RandomHexSecret
        if ($idx -ge 0) {
            $script:lines[$idx] = "${Key}=${val}"
        } else {
            $script:lines += "${Key}=${val}"
        }
        Write-Host "[deploy] Generated strong random secret for $Key in $EnvFile"
        return $true
    }
    return $false
}

$changed = $false
if (Set-OrGenerateSecret "DB_PASSWORD" $true) { $changed = $true }
if (Set-OrGenerateSecret "JWT_SECRET" $true) { $changed = $true }
foreach ($k in @("SETTINGS_ENCRYPTION_KEY", "VAULT_TOKEN", "INGEST_PASSWORD")) {
    if (Set-OrGenerateSecret $k $false) { $changed = $true }
}
if ($changed) {
    Set-Content -Path $EnvFile -Value $lines -Encoding UTF8
}

function Get-EnvVal([string]$Key, [string]$Default) {
    foreach ($ln in $lines) {
        if ($ln -match "^${Key}=(.*)$") {
            $v = $matches[1].Trim()
            if ($v) { return $v }
        }
    }
    return $Default
}

if ($Down) {
    docker compose --env-file $EnvFile down
    exit $LASTEXITCODE
}
if ($Status) {
    docker compose --env-file $EnvFile ps
    exit $LASTEXITCODE
}
if ($Logs) {
    docker compose --env-file $EnvFile logs -f --tail=100
    exit $LASTEXITCODE
}

$libDir = Get-EnvVal "LIBRARY_HOST_DIR" "./library"
if (-not (Test-Path $libDir)) {
    New-Item -ItemType Directory -Path $libDir -Force | Out-Null
    Write-Host "[deploy] Created library folder: $libDir"
}
$storageDir = Get-EnvVal "STORAGE_HOST_DIR" "./data/storage"
if (-not (Test-Path $storageDir)) {
    New-Item -ItemType Directory -Path $storageDir -Force | Out-Null
    Write-Host "[deploy] Created storage folder: $storageDir"
}

Write-Host "[deploy] Starting infrastructure services (db, redis, vault)..."
docker compose --env-file $EnvFile up -d db redis vault
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[deploy] Applying database migrations..."
docker compose --env-file $EnvFile up migrate
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[deploy] Starting application services (api, ai-worker, frontend)..."
if ($NoBuild) {
    docker compose --env-file $EnvFile up -d api ai-worker frontend
} else {
    docker compose --env-file $EnvFile up -d --build api ai-worker frontend
}
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$apiPort = Get-EnvVal "API_PORT" "8080"
$fePort = Get-EnvVal "FRONTEND_PORT" "3000"

Write-Host "[deploy] Waiting for API readiness on http://127.0.0.1:${apiPort}/readyz ..."
$ready = $false
for ($i = 0; $i -lt 30; $i++) {
    try {
        $resp = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:${apiPort}/readyz" -TimeoutSec 2
        if ($resp.StatusCode -eq 200) {
            $ready = $true
            break
        }
    } catch { }
    Start-Sleep -Seconds 2
}

if (-not $ready) {
    Write-Error "[deploy] API did not become ready within 60s."
    docker compose --env-file $EnvFile logs --tail=30 api
    exit 1
}

Write-Host "[deploy] Photobooth is ready at http://localhost:${fePort}"
docker compose --env-file $EnvFile ps
