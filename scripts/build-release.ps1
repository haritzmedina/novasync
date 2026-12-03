param(
    [string]$CertThumbprint = $env:NOVASYNC_SIGN_THUMBPRINT,
    [string]$RclonePath = $env:NOVASYNC_RCLONE
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$versionFile = Join-Path $root "VERSION"
if (-not (Test-Path $versionFile)) {
    throw "VERSION file not found at $versionFile"
}
$appVersion = (Get-Content -LiteralPath $versionFile -Raw).Trim()
if ($appVersion -notmatch '^\d+\.\d+\.\d+$') {
    throw "Invalid semantic version in VERSION: '$appVersion' (expected X.Y.Z)"
}
$peVersion = "$appVersion.0"

function Sync-WinresVersion {
    param([string]$Path, [string]$SemVer, [string]$FourPart)
    if (-not (Test-Path $Path)) { return }
    $json = Get-Content -LiteralPath $Path -Raw | ConvertFrom-Json
    $json.RT_MANIFEST.'#1'.'0409'.identity.version = $FourPart
    $json.RT_VERSION.'#1'.'0000'.fixed.file_version = $FourPart
    $json.RT_VERSION.'#1'.'0000'.fixed.product_version = $FourPart
    $json.RT_VERSION.'#1'.'0000'.info.'0409'.FileVersion = $SemVer
    $json.RT_VERSION.'#1'.'0000'.info.'0409'.ProductVersion = $SemVer
    $json | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath $Path -Encoding UTF8
}

function Resolve-RcloneBinary {
    param([string]$Explicit)
    if (-not [string]::IsNullOrWhiteSpace($Explicit)) {
        if (-not (Test-Path $Explicit)) { throw "RclonePath not found: $Explicit" }
        return (Resolve-Path $Explicit).Path
    }
    if (Test-Path "D:\Installers\rclone.exe") {
        return "D:\Installers\rclone.exe"
    }
    $cmd = Get-Command rclone -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    return ""
}

function Get-OrCreateSigningCert {
    param([string]$Thumbprint)

    if (-not [string]::IsNullOrWhiteSpace($Thumbprint)) {
        $clean = ($Thumbprint -replace '\s', '').ToUpperInvariant()
        foreach ($store in @("Cert:\CurrentUser\My\$clean", "Cert:\LocalMachine\My\$clean")) {
            if (Test-Path $store) {
                return Get-Item $store
            }
        }
        throw "Code signing certificate with thumbprint '$Thumbprint' not found in My stores."
    }

    $existing = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
        Where-Object { $_.Subject -eq "CN=NovaSync" -and $_.NotAfter -gt (Get-Date).AddDays(7) } |
        Sort-Object NotAfter -Descending |
        Select-Object -First 1

    if ($existing) {
        return $existing
    }

    Write-Host "==> Creating self-signed Authenticode certificate (CN=NovaSync) in Cert:\CurrentUser\My..."
    return New-SelfSignedCertificate `
        -Subject "CN=NovaSync" `
        -Type CodeSigningCert `
        -CertStoreLocation "Cert:\CurrentUser\My" `
        -HashAlgorithm SHA256 `
        -KeyExportPolicy Exportable `
        -NotAfter (Get-Date).AddYears(5)
}

function Invoke-SignBinary {
    param(
        [Parameter(Mandatory)][string]$FilePath,
        [Parameter(Mandatory)][System.Security.Cryptography.X509Certificates.X509Certificate2]$Cert
    )

    $sig = $null
    for ($attempt = 1; $attempt -le 4; $attempt++) {
        try {
            $sig = Set-AuthenticodeSignature -FilePath $FilePath -Certificate $Cert -HashAlgorithm SHA256 -TimestampServer "http://timestamp.digicert.com" -ErrorAction Stop
        } catch {
            $sig = $null
        }
        if (-not $sig -or -not $sig.SignerCertificate -or $sig.Status -eq "HashMismatch") {
            try {
                $sig = Set-AuthenticodeSignature -FilePath $FilePath -Certificate $Cert -HashAlgorithm SHA256 -ErrorAction Stop
            } catch {
                $sig = $null
            }
        }
        if ($sig -and $sig.SignerCertificate -and $sig.Status -ne "HashMismatch") {
            break
        }
        if ($attempt -lt 4) {
            Start-Sleep -Seconds 2
        }
    }

    if (-not $sig -or -not $sig.SignerCertificate -or $sig.Status -eq "HashMismatch") {
        throw "Failed to Authenticode-sign '$FilePath' (Status=$($sig.Status)): $($sig.StatusMessage)"
    }
    Write-Host "    Signed $(Split-Path -Leaf $FilePath): Status=$($sig.Status) Thumbprint=$($sig.SignerCertificate.Thumbprint)"
}

Write-Host "==> Preparing NovaSync v$appVersion release build..."
Sync-WinresVersion -Path "$root\build\windows\winres.json" -SemVer $appVersion -FourPart $peVersion
Sync-WinresVersion -Path "$root\build\windows\winres-cli.json" -SemVer $appVersion -FourPart $peVersion

Write-Host "==> Generating Windows icon..."
go run ./scripts/gen-icon.go
if ($LASTEXITCODE -ne 0) { throw "gen-icon failed with exit code $LASTEXITCODE" }

Write-Host "==> Embedding PE resources (.syso)..."
go run github.com/tc-hib/go-winres@v0.3.3 make --in "$root\build\windows\winres.json" --out "$root\cmd\novasync\rsrc" --arch amd64
if ($LASTEXITCODE -ne 0) { throw "go-winres (novasync) failed with exit code $LASTEXITCODE" }
go run github.com/tc-hib/go-winres@v0.3.3 make --in "$root\build\windows\winres-cli.json" --out "$root\cmd\novasync-cli\rsrc" --arch amd64
if ($LASTEXITCODE -ne 0) { throw "go-winres (novasync-cli) failed with exit code $LASTEXITCODE" }

Write-Host "==> Building frontend..."
Push-Location "$root\frontend"
npm run build
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "frontend build failed with exit code $LASTEXITCODE" }
Pop-Location

New-Item -ItemType Directory -Force "$root\bin", "$root\dist" | Out-Null

$signCert = Get-OrCreateSigningCert -Thumbprint $CertThumbprint
$cerOut = "$root\dist\NovaSync-CodeSign.cer"
Export-Certificate -Cert $signCert -FilePath $cerOut -Force | Out-Null

$cliLdflags = "-X novasync/internal/version.Version=$appVersion"
$guiLdflags = "-H windowsgui -X novasync/internal/version.Version=$appVersion"

Write-Host "==> Building novasync-cli.exe..."
go build -ldflags $cliLdflags -o "$root\bin\novasync-cli.exe" ./cmd/novasync-cli
if ($LASTEXITCODE -ne 0) { throw "novasync-cli build failed with exit code $LASTEXITCODE" }
Invoke-SignBinary -FilePath "$root\bin\novasync-cli.exe" -Cert $signCert

Write-Host "==> Building novasync.exe (Wails v2 WebView2)..."
if (Test-Path "$root\bin\novasync.exe") {
    Remove-Item -Force "$root\bin\novasync.exe" -ErrorAction SilentlyContinue
}
go build -tags "desktop,production" -ldflags $guiLdflags -o "$root\bin\novasync.exe" ./cmd/novasync
if ($LASTEXITCODE -ne 0) { throw "novasync build failed with exit code $LASTEXITCODE" }
Invoke-SignBinary -FilePath "$root\bin\novasync.exe" -Cert $signCert

$resolvedRclone = Resolve-RcloneBinary -Explicit $RclonePath
$setupArtifact = "$root\dist\NovaSync-Setup-$appVersion.exe"
$iscc = "C:\Program Files (x86)\Inno Setup 6\ISCC.exe"
if (Test-Path $iscc) {
    Write-Host "==> Compiling Inno Setup installer..."
    $isccArgs = @("/DMyAppVersion=$appVersion")
    if (-not [string]::IsNullOrWhiteSpace($resolvedRclone)) {
        $isccArgs += "/DRclonePath=$resolvedRclone"
    }
    $isccArgs += "$root\installer\NovaSync.iss"

    $ok = $false
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        & $iscc @isccArgs
        if ($LASTEXITCODE -eq 0) {
            $ok = $true
            break
        }
        Write-Warning "ISCC attempt $attempt failed (exit $LASTEXITCODE), retrying in 2s..."
        Start-Sleep -Seconds 2
    }
    if (-not $ok) {
        throw "ISCC failed with exit code $LASTEXITCODE"
    }
    if (Test-Path $setupArtifact) {
        Invoke-SignBinary -FilePath $setupArtifact -Cert $signCert
    }
} else {
    Write-Warning "Inno Setup 6 not found at $iscc; skipping installer packaging."
}

Write-Host "==> Release build complete:"
$artifacts = @(
    "$root\bin\novasync-cli.exe",
    "$root\bin\novasync.exe"
)
if (Test-Path $setupArtifact) {
    $artifacts += $setupArtifact
}
Get-ChildItem "$root\bin", "$root\dist" | Select-Object FullName, Length
Write-Host "==> Artifact SHA256 hashes:"
$hashes = Get-FileHash $artifacts -Algorithm SHA256
$hashes | Select-Object Path, Hash | Format-Table -AutoSize
$checksumLines = $hashes | ForEach-Object { "$($_.Hash.ToLowerInvariant())  $(Split-Path -Leaf $_.Path)" }
$checksumPath = Join-Path $root "dist\SHA256SUMS.txt"
Set-Content -LiteralPath $checksumPath -Value $checksumLines -Encoding ASCII
Write-Host "    Wrote $checksumPath"

$mp = Join-Path $env:ProgramFiles "Windows Defender\MpCmdRun.exe"
if (Test-Path $mp) {
    Write-Host "==> Running local Windows Defender scan..."
    foreach ($art in $artifacts) {
        & $mp -Scan -ScanType 3 -File $art
        if ($LASTEXITCODE -ne 0) {
            throw "Windows Defender flagged or failed scanning '$art' (exit $LASTEXITCODE)"
        }
    }
    Write-Host "==> Windows Defender scan PASSED (0 threats)."
} else {
    Write-Warning "MpCmdRun.exe not found at $mp; skipping local Defender scan."
}
