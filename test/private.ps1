# Opens the private browser on this computer and checks, over the real Tor
# network, that it hides the address, changes it, and never outlives its proxy.
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
$home_ = 'http://naqaa.localhost'
$session = "$env:LOCALAPPDATA\Naqaa\private\session.json"
function Check($what, $ok) { if (-not $ok) { Get-Content "$env:LOCALAPPDATA\Naqaa\naqaa-app.log" -ErrorAction SilentlyContinue; throw "FAILED: $what" }; "ok   $what" }
function Until($seconds, [scriptblock]$test) { foreach ($i in 1..($seconds * 2)) { if (& $test) { return $true }; Start-Sleep -Milliseconds 500 }; $false }
function Ask($method, $path) { curl.exe -s -m 20 -x $script:proxy -X $method -H 'X-Naqaa: 1' "$home_/api/$path" | ConvertFrom-Json }
function Ours { Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*Naqaa\private\profile-*' -or $_.ExecutablePath -eq "$dir\tor\tor.exe" } }
function Open {
  Remove-Item $session -ErrorAction SilentlyContinue
  Start-Process "$dir\Naqaa.exe" '--private'
  Check 'the private browser opens' (Until 30 { Test-Path $session })
  Start-Sleep 1
  $script:proxy = "http://$((Get-Content $session | ConvertFrom-Json).proxy)"
}

Start-Process $Setup '/S' -Wait
$real = (Invoke-RestMethod https://check.torproject.org/api/ip).IP
Open
Check 'nothing opens before Tor is ready' ((Ask GET state).phase -eq 'ready' -or (curl.exe -s -m 20 -x $proxy -o NUL -w '%{http_connect}' https://github.com) -eq '502')
Check 'Tor connects' (Until 150 { $script:s = Ask GET state; $s.phase -eq 'ready' -and $s.ip })
"     exit in $($s.country), next change planned: $($s.until -gt 0)"
Check 'the address is another one' ($s.ip -ne $real)
$seen = curl.exe -s -m 60 -x $proxy https://check.torproject.org/api/ip | ConvertFrom-Json
Check 'sites see a Tor address' ($seen.IsTor -and $seen.IP -ne $real)
Check 'advertising is blocked' ((curl.exe -s -m 20 -x $proxy -o NUL -w '%{http_connect}' https://doubleclick.net) -eq '403')
Check 'this computer is out of reach for sites' ((curl.exe -s -m 20 -x $proxy -o NUL -w '%{http_code}' http://127.0.0.1:47653/) -eq '403')
$before = (Ask GET state).ip
Ask POST new | Out-Null
Check 'the button changes the address' (Until 120 { $script:s = Ask GET state; $s.phase -eq 'ready' -and $s.ip -and $s.ip -ne $before })
Check 'browser and Tor are running' (@(Ours | Where-Object Name -eq 'tor.exe').Count -eq 1 -and @(Ours).Count -gt 2)

Get-CimInstance Win32_Process -Filter "Name='Naqaa.exe'" | Where-Object CommandLine -like '*--private*' | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }
Check 'without Naqaa the browser closes too' (Until 15 { -not (Ours) })

Open
$p = Start-Process $Setup '/S' -Wait -PassThru
Check 'setup works while it is open' ($p.ExitCode -eq 0 -and (Get-Service Naqaa).Status -eq 'Running' -and -not (Ours))

Open
Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*Naqaa\private\profile-*' -and $_.CommandLine -notlike '*--type=*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }
Check 'closing the browser ends Tor' (Until 20 { -not (Ours) })
Check 'and removes its history' (Until 15 { -not (Get-ChildItem "$env:LOCALAPPDATA\Naqaa\private\profile-*") })

Start-Process "$dir\uninstall.exe" "/S _?=$dir" -Wait
Check 'nothing of Tor stays installed' (-not (Test-Path "$dir\tor"))
