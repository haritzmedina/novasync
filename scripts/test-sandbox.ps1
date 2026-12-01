param(
    [string]$SetupPath
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$ver = (Get-Content (Join-Path $root "VERSION") -Raw).Trim()
if ([string]::IsNullOrWhiteSpace($SetupPath)) {
    $SetupPath = Join-Path $root "dist\NovaSync-Setup-$ver.exe"
}
if (-not (Test-Path -LiteralPath $SetupPath)) {
    throw "Setup executable not found: $SetupPath"
}

$sandboxExe = Get-Command WindowsSandbox.exe -ErrorAction SilentlyContinue
if (-not $sandboxExe) {
    throw "WindowsSandbox.exe is not available on this Windows installation."
}

$workDir = Join-Path $root "dist\sandbox-test"
New-Item -ItemType Directory -Force $workDir | Out-Null
Copy-Item -Force $SetupPath (Join-Path $workDir "NovaSync-Setup.exe")
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $workDir "sandbox-report.txt")

$innerScript = @'
$ErrorActionPreference = 'Stop'
$log = 'C:\Users\WDAGUtilityAccount\Desktop\NovaSyncTest\sandbox-report.txt'
function Log($m) { Add-Content -LiteralPath $log -Value "$(Get-Date -Format 'HH:mm:ss') $m" }
try {
    Log 'START: Installing NovaSync silently...'
    $p = Start-Process 'C:\Users\WDAGUtilityAccount\Desktop\NovaSyncTest\NovaSync-Setup.exe' -ArgumentList '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART' -Wait -PassThru
    Log "INSTALL_EXIT=$($p.ExitCode)"
    if ($p.ExitCode -ne 0) { throw "Install failed" }

    $inst = Join-Path $env:LOCALAPPDATA 'Programs\NovaSync'
    $cli = Join-Path $inst 'novasync-cli.exe'
    $rc = Join-Path $inst 'rclone.exe'
    Log "CLI_VER=$(& $cli version)"
    Log "RCLONE_VER=$((& $rc version | Select-Object -First 1))"

    $src = 'C:\Temp\ns_src'; $dst = 'C:\Temp\ns_dst'
    New-Item -ItemType Directory -Force $src, $dst | Out-Null
    Set-Content -Path "$src\hello.txt" -Value 'sandbox-ok'
    & $cli conn add --name s1 --type local --base-path $src | Out-Null
    & $cli conn add --name s2 --type local --base-path $dst | Out-Null
    & $cli job add --name test --side1 s1 --side2 s2 --engine rclone --mode unidirectional_1to2 | Out-Null
    $runOut = & $cli run --job test
    Log "RUN_OUT=$runOut"
    if (-not (Test-Path "$dst\hello.txt")) { throw "Sync did not copy hello.txt" }

    $unins = Join-Path $inst 'unins000.exe'
    $u = Start-Process $unins -ArgumentList '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART' -Wait -PassThru
    Log "UNINSTALL_EXIT=$($u.ExitCode)"
    Log 'SANDBOX_PASS'
} catch {
    Log "SANDBOX_FAIL: $($_.Exception.Message)"
}
'@
Set-Content -LiteralPath (Join-Path $workDir "verify.ps1") -Value $innerScript -Encoding UTF8

$wsb = @"
<Configuration>
  <MappedFolders>
    <MappedFolder>
      <HostFolder>$workDir</HostFolder>
      <SandboxFolder>C:\Users\WDAGUtilityAccount\Desktop\NovaSyncTest</SandboxFolder>
      <ReadOnly>false</ReadOnly>
    </MappedFolder>
  </MappedFolders>
  <LogonCommand>
    <Command>powershell.exe -ExecutionPolicy Bypass -File C:\Users\WDAGUtilityAccount\Desktop\NovaSyncTest\verify.ps1</Command>
  </LogonCommand>
</Configuration>
"@
$wsbPath = Join-Path $workDir "novasync-test.wsb"
Set-Content -LiteralPath $wsbPath -Value $wsb -Encoding UTF8
Write-Host "Launching Windows Sandbox with $wsbPath..."
Start-Process -FilePath $sandboxExe.Source -ArgumentList $wsbPath
Write-Host "Results will be written to $(Join-Path $workDir 'sandbox-report.txt')"
