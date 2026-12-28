# Proves that an installed copy of an older version updates itself to $Want.
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Want)
$ErrorActionPreference = 'Stop'
$file = "$env:ProgramData\Naqaa\runtime.json"
Start-Process $Setup '/S' -Wait
Start-Sleep 10
$rt = Get-Content $file | ConvertFrom-Json
"installed $($rt.version)"
if ($rt.version -eq $Want) { throw 'this is the new version already' }

# The same as pressing the button twice: look for it, then install it.
$h = @{ 'X-Naqaa-Token' = $rt.token; 'X-Naqaa' = '1' }
$found = Invoke-RestMethod "http://$($rt.addr)/api/upgrade" -Method Post -Headers $h -Body '{"install":false}' -TimeoutSec 120
"it found $($found.update.latest)"
try { Invoke-RestMethod "http://$($rt.addr)/api/upgrade" -Method Post -Headers $h -Body '{"install":true}' -TimeoutSec 300 | Out-Null } catch { "the service went away: $_" }

foreach ($i in 1..60) {
  Start-Sleep 5
  $v = try { (Get-Content $file | ConvertFrom-Json).version } catch { '' }
  if ($v -eq $Want) { break }
}
Get-Content "$env:ProgramData\Naqaa\naqaa.log"
if ($v -ne $Want) { throw "still $v after five minutes" }
(Get-Service Naqaa).WaitForStatus('Running', '00:00:30')
Clear-DnsClientCache
if (-not (Resolve-DnsName github.com -Type A -ErrorAction SilentlyContinue)) { throw 'the internet does not work afterwards' }
"updated itself from $($rt.version) to $v"
