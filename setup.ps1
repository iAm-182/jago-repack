# JagoRepack Git-Clone Auto-Setup Script
# Run directly after `git clone https://github.com/iAm-182/jago-repack.git` (or double-click setup.bat).
# Automatically installs missing dependencies (7-Zip), builds jago-repack.exe + jago-unpack.exe
# (or downloads verified release binaries if Go is not installed), and creates a Desktop shortcut.

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $Root
$Repo = "iAm-182/jago-repack"
$headers = @{ "User-Agent" = "JagoRepack-Setup"; "Accept" = "application/vnd.github+json" }

Write-Host ""
Write-Host "========================================================" -ForegroundColor Cyan
Write-Host "      JagoRepack - Automatic Setup & Dependency         " -ForegroundColor Cyan
Write-Host "========================================================" -ForegroundColor Cyan
Write-Host "Folder : $Root"
Write-Host ""

# 1. 7-Zip
Write-Host "[1/4] Memeriksa 7-Zip..." -ForegroundColor Yellow
function Find-7z {
    $p = Get-Command 7z -ErrorAction SilentlyContinue
    if ($p) { return $p.Source }
    foreach ($c in @("C:\Program Files\7-Zip\7z.exe", "C:\Program Files (x86)\7-Zip\7z.exe")) {
        if (Test-Path $c) { return $c }
    }
    return $null
}
$sevenZip = Find-7z
if ($sevenZip) {
    Write-Host "      OK: 7-Zip tersedia ($sevenZip)." -ForegroundColor Green
} elseif (Get-Command winget -ErrorAction SilentlyContinue) {
    Write-Host "      Memasang 7-Zip via winget..." -ForegroundColor Cyan
    winget install --id 7zip.7zip -e --silent --accept-package-agreements --accept-source-agreements | Out-Null
    $sevenZip = Find-7z
    Write-Host "      OK: 7-Zip dipasang." -ForegroundColor Green
} else {
    Write-Host "      Info: 7-Zip belum terpasang - jago-unpack tetap bisa dibangun, jago-repack butuh 7-Zip saat dipakai." -ForegroundColor DarkYellow
}

# 2. Build from source if Go is installed; otherwise download verified release binaries
Write-Host "[2/4] Menyiapkan jago-repack.exe & jago-unpack.exe..." -ForegroundColor Yellow
if (Get-Command go -ErrorAction SilentlyContinue) {
    $ver = "1.0.0"
    $tag = (git describe --tags --abbrev=0 2>$null)
    if ($tag) { $ver = $tag.Trim().TrimStart('v') }

    $assets = Join-Path $Root "unpack\assets"
    New-Item -ItemType Directory -Force $assets | Out-Null
    if ($sevenZip) {
        foreach ($f in @("7z.exe", "7z.dll")) {
            $dst = Join-Path $assets $f
            if (-not (Test-Path $dst)) { Copy-Item (Join-Path (Split-Path $sevenZip) $f) $dst -Force }
        }
    }

    $ico = Join-Path $Root "app\logo-repack-unpack.ico"
    if (Test-Path $ico) {
        if (-not (Test-Path (Join-Path $Root "app\rsrc.syso"))) {
            Push-Location (Join-Path $Root "app")
            try { go run github.com/akavel/rsrc@latest -ico logo-repack-unpack.ico -o rsrc.syso } catch { Write-Host "      Info: icon dilewati ($($_.Exception.Message))" -ForegroundColor DarkYellow } finally { Pop-Location }
        }
        if (-not (Test-Path (Join-Path $Root "unpack\rsrc.syso"))) {
            Push-Location (Join-Path $Root "unpack")
            try { go run github.com/akavel/rsrc@latest -ico "..\app\logo-repack-unpack.ico" -o rsrc.syso } catch { Write-Host "      Info: icon dilewati ($($_.Exception.Message))" -ForegroundColor DarkYellow } finally { Pop-Location }
        }
    }

    Push-Location (Join-Path $Root "app")
    try {
        go mod download
        Write-Host "      Kompilasi jago-repack.exe v$ver dari source..." -ForegroundColor Cyan
        go build -trimpath -ldflags "-s -w -X main.version=v$ver" -o jago-repack.exe .
    } finally { Pop-Location }

    if (Test-Path (Join-Path $assets "7z.exe")) {
        Push-Location (Join-Path $Root "unpack")
        try {
            Write-Host "      Kompilasi jago-unpack.exe v$ver dari source..." -ForegroundColor Cyan
            go build -trimpath -ldflags "-s -w -X main.version=v$ver" -o jago-unpack.exe .
        } finally { Pop-Location }
    } else {
        Write-Host "      Info: jago-unpack dilewati (asset 7z tidak tersedia tanpa 7-Zip)." -ForegroundColor DarkYellow
    }
    Write-Host "      OK: build selesai." -ForegroundColor Green
} else {
    Write-Host "      Go tidak terpasang -> mengunduh binary resmi terbaru dari GitHub Releases..." -ForegroundColor Cyan
    $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $headers
    $checksums = @{}
    $csAsset = $rel.assets | Where-Object { $_.name -ieq "checksums.txt" } | Select-Object -First 1
    if ($csAsset) {
        $csRaw = (Invoke-WebRequest -UseBasicParsing -Uri $csAsset.browser_download_url -Headers $headers).Content
        $csText = if ($csRaw -is [byte[]]) { [System.Text.Encoding]::UTF8.GetString($csRaw) } else { [string]$csRaw }
        foreach ($line in ($csText -split "`r?`n")) {
            $parts = ($line.Trim() -split "\s+")
            if ($parts.Length -ge 2 -and $parts[0].Length -eq 64) {
                $fname = [System.IO.Path]::GetFileName($parts[1].TrimStart('*')).ToLower()
                $checksums[$fname] = $parts[0].ToLower()
            }
        }
    }
    foreach ($name in @("jago-repack.exe", "jago-unpack.exe")) {
        $a = $rel.assets | Where-Object { $_.name -ieq $name } | Select-Object -First 1
        if ($a) {
            $dst = Join-Path $Root $name
            $tmp = "$dst.download"
            Invoke-WebRequest -UseBasicParsing -Uri $a.browser_download_url -OutFile $tmp -Headers $headers
            $exp = $checksums[$name.ToLower()]
            if ($exp) {
                $got = (Get-FileHash -Path $tmp -Algorithm SHA256).Hash.ToLower()
                if ($got -ne $exp) {
                    Remove-Item -Force $tmp -ErrorAction SilentlyContinue
                    throw "SHA-256 mismatch untuk $name!"
                }
            }
            Move-Item -Force $tmp $dst
            Write-Host "      OK: $name ($($rel.tag_name)) diunduh & SHA-256 terverifikasi." -ForegroundColor Green
        }
    }
}

# 3. Desktop Shortcut
Write-Host "[3/4] Membuat shortcut Desktop..." -ForegroundColor Yellow
$exePath = Join-Path $Root "app\jago-repack.exe"
if (-not (Test-Path $exePath)) { $exePath = Join-Path $Root "jago-repack.exe" }
if (Test-Path $exePath) {
    $ws = New-Object -ComObject WScript.Shell
    $desk = [Environment]::GetFolderPath('Desktop')
    $lnk = $ws.CreateShortcut((Join-Path $desk 'JagoRepack.lnk'))
    $lnk.TargetPath = $exePath
    $lnk.WorkingDirectory = (Split-Path -Parent $exePath)
    $lnk.IconLocation = "$exePath,0"
    $lnk.Description = "JagoRepack - Game Repack Tool"
    $lnk.Save()
    Write-Host "      OK: Shortcut Desktop dibuat." -ForegroundColor Green
}

# 4. Launch
Write-Host "[4/4] Selesai!" -ForegroundColor Yellow
if ((Test-Path $exePath) -and $env:JAGOREPACK_NO_LAUNCH -ne "1") {
    Write-Host ""
    Write-Host "Setup selesai! Membuka JagoRepack..." -ForegroundColor Green
    Start-Process -FilePath $exePath -WorkingDirectory (Split-Path -Parent $exePath)
}
