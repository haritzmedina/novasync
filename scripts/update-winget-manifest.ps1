param(
    [string]$Version = (Get-Content (Join-Path (Split-Path -Parent $PSScriptRoot) "VERSION") -Raw).Trim(),
    [string]$SetupPath
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($SetupPath)) {
    $SetupPath = Join-Path $root "dist\NovaSync-Setup-$Version.exe"
}
if (-not (Test-Path -LiteralPath $SetupPath)) {
    throw "Setup executable not found: $SetupPath"
}

$sha = (Get-FileHash -LiteralPath $SetupPath -Algorithm SHA256).Hash.ToUpperInvariant()
$dir = Join-Path $root "packaging\winget"
foreach ($file in Get-ChildItem $dir -Filter "*.yaml") {
    $txt = Get-Content -LiteralPath $file.FullName -Raw
    $txt = $txt -replace 'PackageVersion:\s*\S+', "PackageVersion: $Version"
    $txt = $txt -replace 'releases/download/v[^/]+/NovaSync-Setup-[^/\s]+\.exe', "releases/download/v$Version/NovaSync-Setup-$Version.exe"
    $txt = $txt -replace 'InstallerSha256:\s*\S+', "InstallerSha256: $sha"
    Set-Content -LiteralPath $file.FullName -Value $txt -Encoding UTF8 -NoNewline
}
Write-Host "Updated Winget manifests in $dir for v$Version (SHA256=$sha)"
