# Proves that an installed copy updates itself from the newest GitHub release.
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Want)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
Start-Process $Setup '/S' -Wait

# The same program under an old version number.
New-Item -ItemType File assets/extension.zip -Force | Out-Null
$env:CGO_ENABLED = '0'
go build -ldflags '-s -w -H windowsgui -X main.version=0.0.1' -o old.exe .
if ($LASTEXITCODE) { throw 'build failed' }
Stop-Service Naqaa
Copy-Item old.exe "$dir\Naqaa.exe" -Force
$old = (Get-FileHash "$dir\Naqaa.exe").Hash
Start-Service Naqaa

$log = "$env:ProgramData\Naqaa\naqaa.log"
foreach ($i in 1..60) {
  Start-Sleep 5
  $v = try { (Get-Content "$env:ProgramData\Naqaa\runtime.json" | ConvertFrom-Json).version } catch { '' }
  if ($v -eq $Want) { break }
}
Get-Content $log
if ($v -ne $Want) { throw "still $v after five minutes" }
if ((Get-FileHash "$dir\Naqaa.exe").Hash -eq $old) { throw 'the program file is still the old one' }
(Get-Service Naqaa).WaitForStatus('Running', '00:00:30')
Start-Sleep 5
if (-not (Get-Process Naqaa | Where-Object SessionId -ne 0)) { Write-Warning 'no tray icon in a user session (this runner may have none)' }
"updated itself from 0.0.1 to $v"
