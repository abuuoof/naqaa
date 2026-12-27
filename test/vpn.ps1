# Sends this computer through two WireGuard servers that run on it, and checks
# that it never goes out on its own while the VPN is on. The servers answer any
# ping, each with its own TTL, so the TTL tells which way a ping went.
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Server)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
$data = "$env:ProgramData\Naqaa"
function Check($what, $ok) {
  if (-not $ok) {
    Api vpn | ConvertTo-Json -ErrorAction SilentlyContinue
    Get-NetAdapter | Format-Table Name, InterfaceDescription, Status | Out-String
    Get-NetRoute -InterfaceAlias 'Naqaa VPN' -ErrorAction SilentlyContinue | Out-String
    Get-Content "$data\naqaa.log" -Tail 120 -ErrorAction SilentlyContinue
    foreach ($n in 'A', 'B') { "---- server $n"; Get-Content "$tmp\$n.log" -Tail 40 -ErrorAction SilentlyContinue }
    throw "FAILED: $what"
  }
  "ok   $what"
}
function Until($seconds, [scriptblock]$test) { foreach ($i in 1..($seconds * 2)) { if (& $test) { return $true }; Start-Sleep -Milliseconds 500 }; $false }
function Api($path, $body) {
  $r = Get-Content "$data\runtime.json" | ConvertFrom-Json
  $h = @{ 'X-Naqaa' = '1'; 'X-Naqaa-Token' = $r.token }
  $a = @{ Uri = "http://$($r.addr)/api/$path"; Headers = $h; NoProxy = $true; TimeoutSec = 20 }
  if ($null -ne $body) { $a.Method = 'Post'; $a.Body = [Text.Encoding]::UTF8.GetBytes(($body | ConvertTo-Json)) }
  Invoke-RestMethod @a
}
function Ttl($ip) { if ("$(ping.exe -n 1 -w 1500 $ip)" -match '(?i)TTL=(\d+)') { [int]$Matches[1] } else { 0 } }
function Ping6($ip) { "$(ping.exe -6 -n 1 -w 1500 $ip)" -match '(?i)time[=<]' }
function Way($ip) { (Find-NetRoute -RemoteIPAddress $ip | Select-Object -Last 1).InterfaceAlias }
function Resolves($name) { try { @([Net.Dns]::GetHostAddresses($name) | Where-Object { "$_" -notin '0.0.0.0', '::' }).Count -gt 0 } catch { $false } }
$far = '203.0.113.9'  # reserved for documentation: nobody answers there
$far6 = '2001:db8::9'

$tmp = (New-Item -ItemType Directory (Join-Path $env:TEMP ([Guid]::NewGuid()))).FullName
$a = Start-Process $Server "$tmp A 51820 77" -PassThru -NoNewWindow -RedirectStandardOutput "$tmp\A.log"
$b = Start-Process $Server "$tmp B 51821 88" -PassThru -NoNewWindow -RedirectStandardOutput "$tmp\B.log"
Check 'the test servers run' (Until 10 { (Test-Path "$tmp\A.conf") -and (Test-Path "$tmp\B.conf") })

$own = Way $far
Start-Process $Setup '/S' -Wait
Start-Sleep 5
Check 'nothing changes by itself' ((Way $far) -eq $own -and (Ttl $far) -eq 0)
foreach ($n in 'A', 'B') { Api vpn @{ name = "$n.conf"; text = (Get-Content "$tmp\$n.conf" -Raw) } | Out-Null }
Check 'two servers are there' ((Api vpn).servers.Count -eq 2)
$secret = ((Get-Content "$tmp\A.conf") -match 'PrivateKey')[0].Split(' ')[2]
Check 'the keys are not readable in the file' (-not [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes("$data\vpn.dat")).Contains($secret))

Api vpn @{ on = $true } | Out-Null
Check 'the VPN connects' (Until 40 { (Api vpn).phase -eq 'ready' })
Check 'traffic goes through server A' ((Ttl $far) -eq 77)
Check 'IPv6 goes there too' (Ping6 $far6)
Check 'an ad server is still blocked' (-not (Resolves 'doubleclick.net'))
Check 'the home network stays outside' ((Way (Get-NetRoute -DestinationPrefix 0.0.0.0/0 | Sort-Object RouteMetric | Select-Object -First 1).NextHop) -ne 'Naqaa VPN')

# Pings all the time during a change: whatever is answered came from a server,
# and the way out must never be the computer's own.
$watch = Start-Job { param($far) foreach ($i in 1..200) { (Find-NetRoute -RemoteIPAddress $far | Select-Object -Last 1).InterfaceAlias } } -ArgumentList $far
Start-Sleep 3
Api vpn-next @{} | Out-Null
Check 'the button changes to server B' (Until 20 { (Api vpn).server -eq 'B' -and (Ttl $far) -eq 88 })
Start-Sleep 2
$ways = @(Receive-Job $watch | Sort-Object -Unique); Stop-Job $watch
Check "the real address was never used in between ($ways)" ($ways.Count -eq 1 -and $ways[0] -eq 'Naqaa VPN')

$service = (Get-CimInstance Win32_Service -Filter "Name='Naqaa'").ProcessId
Stop-Process -Id $service -Force
Check 'after a crash the VPN comes back' (Until 60 { try { (Get-CimInstance Win32_Service -Filter "Name='Naqaa'").ProcessId -notin 0, $service -and (Api vpn).phase -eq 'ready' } catch { $false } })

Api vpn @{ on = $false } | Out-Null
Check 'switching off gives the own way back' ((Way $far) -eq $own -and (Ttl $far) -eq 0)
Check 'the adapter is gone' (-not (Get-NetAdapter -Name 'Naqaa VPN' -ErrorAction SilentlyContinue))
Check 'the internet works' (Until 20 { Resolves 'github.com' })

Api vpn @{ on = $true } | Out-Null
Check 'it connects again' (Until 40 { (Api vpn).phase -eq 'ready' })
if ((Api vpn).server -eq 'A') { $dead, $left = $a, 'B' } else { $dead, $left = $b, 'A' }
Stop-Process -Id $dead.Id -Force
Check 'without the server nothing goes out openly' ((Way $far) -eq 'Naqaa VPN' -and (Ttl $far) -eq 0)
Check 'a silent server is left for the next' (Until 260 { $s = Api vpn; $s.server -eq $left -and $s.phase -eq 'ready' })

Start-Process "$dir\uninstall.exe" "/S _?=$dir" -Wait
Check 'removing Naqaa gives the own way back' ((Way $far) -eq $own)
Check 'the driver is gone' (-not (Get-CimInstance Win32_SystemDriver -Filter "Name='WireGuard'"))
Check 'nothing is left in the program folder' (-not (Test-Path "$dir\wireguard.dll"))
Check 'the internet works afterwards' (Until 20 { Resolves 'github.com' })
exit 0 # a failed check throws; without this the step ends with the code of the last ping, which got no answer on purpose
