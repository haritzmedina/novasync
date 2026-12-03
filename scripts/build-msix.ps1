param(
    [string]$Publisher = "CN=BEE21EFA-9821-444E-BB39-44BBABD1C84B",
    [string]$PackageName = "hmsoft.Novasync"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$ver = (Get-Content (Join-Path $root "VERSION") -Raw).Trim()

$makeappx = Get-ChildItem "C:\Program Files (x86)\Windows Kits\10\bin" -Recurse -Filter makeappx.exe -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -match '\\x64\\' } |
    Sort-Object FullName -Descending |
    Select-Object -First 1 -ExpandProperty FullName
if (-not $makeappx) {
    throw "makeappx.exe not found. Install the Windows 10/11 SDK to build MSIX packages."
}

$stage = Join-Path $root "dist\msix-stage"
Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $stage
New-Item -ItemType Directory -Force "$stage\Assets" | Out-Null

go run ./scripts/gen-msix-assets.go "$stage\Assets"
if ($LASTEXITCODE -ne 0) { throw "gen-msix-assets failed" }

Copy-Item "$root\bin\novasync.exe", "$root\bin\novasync-cli.exe" $stage
Copy-Item "$root\build\windows\icon.ico" "$stage\novasync.ico"
$rcloneSrc = $env:NOVASYNC_RCLONE
if ([string]::IsNullOrWhiteSpace($rcloneSrc) -or -not (Test-Path $rcloneSrc)) {
    if (Test-Path "D:\Installers\rclone.exe") { $rcloneSrc = "D:\Installers\rclone.exe" }
}
if (-not [string]::IsNullOrWhiteSpace($rcloneSrc) -and (Test-Path $rcloneSrc)) {
    Copy-Item $rcloneSrc "$stage\rclone.exe"
}

$manifest = Get-Content "$root\packaging\msix\AppxManifest.xml" -Raw
$manifest = $manifest -creplace '\bVersion="[^"]+"', "Version=`"$ver.0`""
if (-not [string]::IsNullOrWhiteSpace($Publisher)) {
    $manifest = $manifest -creplace '\bPublisher="[^"]+"', "Publisher=`"$Publisher`""
}
if (-not [string]::IsNullOrWhiteSpace($PackageName)) {
    $manifest = $manifest -creplace '\bName="hmsoft\.Novasync"', "Name=`"$PackageName`""
}
Set-Content -LiteralPath "$stage\AppxManifest.xml" -Value $manifest -Encoding UTF8

$outMsix = Join-Path $root "dist\NovaSync-$ver-x64.msix"
& $makeappx pack /d $stage /p $outMsix /o
if ($LASTEXITCODE -ne 0) { throw "makeappx failed with exit code $LASTEXITCODE" }
Write-Host "Built MSIX package: $outMsix (ready to upload to Microsoft Partner Center)."
