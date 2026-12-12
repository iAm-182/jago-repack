# JagoRepack 1-Click Windows Installer
# Usage:
#   irm https://raw.githubusercontent.com/iAm-182/jago-repack/main/install.ps1 | iex
# Optional custom folder:
#   $env:JAGOREPACK_DIR = "E:\JagoRepack"; irm https://raw.githubusercontent.com/iAm-182/jago-repack/main/install.ps1 | iex

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = "iAm-182/jago-repack"
$InstallDir = if ($env:JAGOREPACK_DIR) { $env:JAGOREPACK_DIR } else { Join-Path $env:LOCALAPPDATA "JagoRepack" }

Write-Host ""
Write-Host "========================================================" -ForegroundColor Cyan
Write-Host "     JagoRepack - 1-Click Installer (Windows Desktop)    " -ForegroundColor Cyan
Write-Host "========================================================" -ForegroundColor Cyan
Write-Host "Install folder : $InstallDir"
Write-Host ""

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# 1. Fetch latest release metadata from GitHub
Write-Host "[1/4] Mencari rilis terbaru JagoRepack di GitHub..." -ForegroundColor Yellow
$headers = @{ "User-Agent" = "JagoRepack-Installer"; "Accept" = "application/vnd.github+json" }
$rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $headers
$ver = $rel.tag_name
Write-Host "      Versi terbaru: $ver" -ForegroundColor Green

function Get-AssetUrl($release, $name) {
    $a = $release.assets | Where-Object { $_.name -ieq $name } | Select-Object -First 1
    if ($a) { return $a.browser_download_url }
    return $null
}

# 2. Download checksums.txt (GitHub S3 serves release .txt as application/octet-stream -> decode byte[] in PS 5.1)
Write-Host "[2/4] Mengunduh & verifikasi file..." -ForegroundColor Yellow
$checksums = @{}
$csUrl = Get-AssetUrl $rel "checksums.txt"
if (-not $csUrl) { throw "checksums.txt tidak ditemukan pada rilis $ver" }
$csRaw = (Invoke-WebRequest -UseBasicParsing -Uri $csUrl -Headers $headers).Content
$csText = if ($csRaw -is [byte[]]) { [System.Text.Encoding]::UTF8.GetString($csRaw) } else { [string]$csRaw }
foreach ($line in ($csText -split "`r?`n")) {
    $parts = ($line.Trim() -split "\s+")
    if ($parts.Length -ge 2 -and $parts[0].Length -eq 64) {
        $fname = [System.IO.Path]::GetFileName($parts[1].TrimStart('*')).ToLower()
        $checksums[$fname] = $parts[0].ToLower()
    }
}
if ($checksums.Count -eq 0) {
    throw "Gagal membaca daftar SHA-256 dari checksums.txt"
}

function Download-Verified($url, $dest, $assetName) {
    $tmp = "$dest.download"
    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $tmp -Headers $headers
    $expected = $checksums[$assetName.ToLower()]
    if (-not $expected) {
        Remove-Item -Force $tmp -ErrorAction SilentlyContinue
        throw "Checksum SHA-256 untuk $assetName tidak ditemukan di checksums.txt"
    }
    $got = (Get-FileHash -Path $tmp -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $expected) {
        Remove-Item -Force $tmp -ErrorAction SilentlyContinue
        throw "SHA-256 mismatch untuk $assetName! (expected $expected, got $got)"
    }
    Write-Host "      SHA-256 terverifikasi: $assetName" -ForegroundColor Green
    if (Test-Path $dest) {
        $old = "$dest.old"
        Remove-Item -Force $old -ErrorAction SilentlyContinue
        Move-Item -Force $dest $old -ErrorAction SilentlyContinue
    }
    Move-Item -Force $tmp $dest
}

foreach ($name in @("jago-repack.exe", "jago-unpack.exe")) {
    $u = Get-AssetUrl $rel $name
    if (-not $u) { throw "$name tidak ditemukan di rilis $ver" }
    Download-Verified $u (Join-Path $InstallDir $name) $name
}

# 3. Ensure 7-Zip (dipakai jago-repack untuk baca/tulis arsip)
Write-Host "[3/4] Memeriksa 7-Zip..." -ForegroundColor Yellow
$has7z = (Get-Command 7z -ErrorAction SilentlyContinue) -or (Test-Path "C:\Program Files\7-Zip\7z.exe") -or (Test-Path "C:\Program Files (x86)\7-Zip\7z.exe")
if ($has7z) {
    Write-Host "      7-Zip sudah terpasang." -ForegroundColor Green
} elseif (Get-Command winget -ErrorAction SilentlyContinue) {
    Write-Host "      Memasang 7-Zip otomatis via winget..." -ForegroundColor Cyan
    winget install --id 7zip.7zip -e --silent --accept-package-agreements --accept-source-agreements | Out-Null
    Write-Host "      7-Zip selesai dipasang." -ForegroundColor Green
} else {
    Write-Host "      7-Zip tidak ditemukan (winget tidak tersedia). Install manual dari https://7-zip.org" -ForegroundColor DarkYellow
}

# 4. Create Desktop & Start Menu shortcuts
Write-Host "[4/4] Membuat shortcut Desktop & Start Menu..." -ForegroundColor Yellow
$exePath = Join-Path $InstallDir "jago-repack.exe"
$ws = New-Object -ComObject WScript.Shell
foreach ($targetLnk in @(
    (Join-Path ([Environment]::GetFolderPath('Desktop')) 'JagoRepack.lnk'),
    (Join-Path ([Environment]::GetFolderPath('Programs')) 'JagoRepack.lnk')
)) {
    try {
        $lnk = $ws.CreateShortcut($targetLnk)
        $lnk.TargetPath = $exePath
        $lnk.WorkingDirectory = $InstallDir
        $lnk.IconLocation = "$exePath,0"
        $lnk.Description = "JagoRepack - Game Repack Tool"
        $lnk.Save()
    } catch {}
}

Write-Host ""
Write-Host "SELESAI! JagoRepack $ver berhasil dipasang di:" -ForegroundColor Green
Write-Host "  $exePath" -ForegroundColor White
Write-Host "  Shortcut Desktop: JagoRepack.lnk" -ForegroundColor White
Write-Host "  Auto-Update aktif via tombol 'Cek Update' di aplikasi!" -ForegroundColor Cyan
Write-Host ""

if ($env:JAGOREPACK_NO_LAUNCH -ne "1") {
    Start-Process -FilePath $exePath -WorkingDirectory $InstallDir
}
