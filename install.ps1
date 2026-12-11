$ErrorActionPreference = "Stop"
Write-Host "=== JagoRepack setup ===" -ForegroundColor Cyan

function Refresh-Path {
    $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
}

function Install-Winget($id, $name) {
    $wg = Get-Command winget -ErrorAction SilentlyContinue
    if (-not $wg) {
        Write-Host "$name tidak ada dan winget juga tidak ada." -ForegroundColor Red
        Write-Host "Install manual dulu, lalu jalankan setup.bat lagi." -ForegroundColor Red
        exit 1
    }
    Write-Host "  install $name via winget ..."
    winget install --id $id -e --silent --accept-source-agreements --accept-package-agreements
    Refresh-Path
}

Write-Host "[1/5] cek Go ..."
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Install-Winget "GoLang.Go" "Go"
}
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host "Go tetap tidak ditemukan - buka terminal baru lalu jalankan setup lagi." -ForegroundColor Red
    exit 1
}
Write-Host "  $(go version)"

Write-Host "[2/5] cek 7-Zip ..."
function Find-7z {
    $p = Get-Command 7z -ErrorAction SilentlyContinue
    if ($p) { return $p.Source }
    foreach ($c in @("C:\Program Files\7-Zip\7z.exe", "C:\Program Files (x86)\7-Zip\7z.exe")) {
        if (Test-Path $c) { return $c }
    }
    return $null
}
$sevenZip = Find-7z
if (-not $sevenZip) {
    Install-Winget "7zip.7zip" "7-Zip"
    $sevenZip = Find-7z
}
if (-not $sevenZip) {
    Write-Host "7-Zip tetap tidak ditemukan - install manual dari https://7-zip.org" -ForegroundColor Red
    exit 1
}
Write-Host "  $sevenZip"

Write-Host "[3/5] siapkan asset unpack ..."
$assets = Join-Path $PSScriptRoot "unpack\assets"
New-Item -ItemType Directory -Force $assets | Out-Null
foreach ($f in @("7z.exe", "7z.dll")) {
    $dst = Join-Path $assets $f
    if (-not (Test-Path $dst)) {
        Copy-Item (Join-Path (Split-Path $sevenZip) $f) $dst -Force
        Write-Host "  copy $f"
    } else {
        Write-Host "  $f sudah ada"
    }
}
if (-not (Test-Path "C:\Program Files (x86)\Microsoft\EdgeWebView\Application")) {
    Write-Host "  catatan: WebView2 tidak terdeteksi - jago-repack akan pakai jendela Edge app mode (tetap jalan)." -ForegroundColor Yellow
}

Write-Host "[4/5] siapkan icon ..."
$ico = Join-Path $PSScriptRoot "app\logo-repack-unpack.ico"
if (Test-Path $ico) {
    if (-not (Test-Path (Join-Path $PSScriptRoot "app\rsrc.syso"))) {
        Push-Location (Join-Path $PSScriptRoot "app")
        try { go run github.com/akavel/rsrc@latest -ico logo-repack-unpack.ico -o rsrc.syso } finally { Pop-Location }
    }
    if (-not (Test-Path (Join-Path $PSScriptRoot "unpack\rsrc.syso"))) {
        Push-Location (Join-Path $PSScriptRoot "unpack")
        try { go run github.com/akavel/rsrc@latest -ico "..\app\logo-repack-unpack.ico" -o rsrc.syso } finally { Pop-Location }
    }
} else {
    Write-Host "  icon tidak ada - lanjut tanpa icon"
}

Write-Host "[5/5] build ..."
Push-Location (Join-Path $PSScriptRoot "app")
try {
    go mod download
    go build -o jago-repack.exe .
} finally { Pop-Location }
Push-Location (Join-Path $PSScriptRoot "unpack")
try {
    go build -trimpath -ldflags "-s -w" -o jago-unpack.exe .
} finally { Pop-Location }

Write-Host ""
Write-Host "=== SELESAI ===" -ForegroundColor Green
Write-Host "  app\jago-repack.exe   (tool repack untuk kawan)"
Write-Host "  unpack\jago-unpack.exe (helper extract untuk buyer)"
