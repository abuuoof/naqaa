# Installs the setup file on this computer, checks it, and removes it again.
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
function Check($what, $ok) { if (-not $ok) { throw "FAILED: $what" }; "ok   $what" }
function Dns { (Get-DnsClientServerAddress -AddressFamily IPv4 | Where-Object ServerAddresses).ServerAddresses }
function Resolves($name) { try { @([Net.Dns]::GetHostAddresses($name) | Where-Object { "$_" -notin '0.0.0.0', '::' }).Count -gt 0 } catch { $false } }

$before = "$(Dns)"
$p = Start-Process $Setup '/S' -Wait -PassThru
Check 'setup ends without an error' ($p.ExitCode -eq 0)
Check 'service runs' ((Get-Service Naqaa).Status -eq 'Running')
Start-Sleep 10
Check 'DNS goes through Naqaa' ((Dns) -contains '127.0.0.1')
Check 'an ad server is blocked' (-not (Resolves 'doubleclick.net'))
Check 'GitHub still resolves' (Resolves 'github.com')
Check 'HTTPS works' ((Invoke-WebRequest https://github.com -UseBasicParsing).StatusCode -eq 200)

$p = Start-Process $Setup '/S' -Wait -PassThru
Check 'installing over it works' ($p.ExitCode -eq 0 -and (Get-Service Naqaa).Status -eq 'Running')

Start-Process "$dir\uninstall.exe" "/S _?=$dir" -Wait
Check 'service is gone' (-not (Get-Service Naqaa -ErrorAction SilentlyContinue))
Check 'original DNS is back' ("$(Dns)" -eq $before)
Clear-DnsClientCache
Check 'internet works afterwards' (Resolves 'github.com')
