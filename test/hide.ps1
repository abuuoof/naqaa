# Hides the address of all browsers over the real Tor network, and checks that
# Windows' own proxy settings always come back.
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
$inet = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$own = 'HKCU:\Software\Naqaa'
$chrome = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe').'(default)'
function Settings { $p = Get-ItemProperty $inet; "$($p.ProxyEnable)|$($p.ProxyServer)|$($p.ProxyOverride)|$($p.AutoConfigURL)" }
function Check($what, $ok) { if (-not $ok) { Settings; Get-Content "$env:LOCALAPPDATA\Naqaa\naqaa-app.log" -ErrorAction SilentlyContinue; throw "FAILED: $what" }; "ok   $what" }
function Until($seconds, [scriptblock]$test) { foreach ($i in 1..($seconds * 2)) { if (& $test) { return $true }; Start-Sleep -Milliseconds 500 }; $false }
function Proc($mode) { Get-CimInstance Win32_Process -Filter "Name='Naqaa.exe'" | Where-Object CommandLine -like "*$mode*" }
function EndProc($mode) { Proc $mode | ForEach-Object { Stop-Process -Id $_.ProcessId -Force } }
function Hidden { (Get-ItemProperty $inet).ProxyServer -like 'http=127.0.0.1:*' -and (Get-ItemProperty $inet).ProxyEnable -eq 1 }
function Browse($url) { # what an ordinary Chrome sees
  $profile_ = Join-Path $env:TEMP ([Guid]::NewGuid())
  $out = "$profile_.txt"
  $p = Start-Process $chrome "--headless=new --no-first-run --user-data-dir=$profile_ --timeout=40000 --dump-dom $url" -RedirectStandardOutput $out -RedirectStandardError "$out.err" -PassThru
  if (-not $p.WaitForExit(60000)) { $p.Kill($true) }
  # A page that fails prints nothing; the reason is in the error output.
  "$(Get-Content $out -Raw)" + ((Get-Content "$out.err" | Select-String 'Page load failed') -join ' ')
}
function Want($on) { New-Item $own -Force:$false -ErrorAction SilentlyContinue | Out-Null; Set-ItemProperty $own Hide $on -Type DWord }

# Settings that somebody else made earlier.
Set-ItemProperty $inet ProxyEnable 0 -Type DWord
Set-ItemProperty $inet ProxyServer 'old.example:8080'
Set-ItemProperty $inet ProxyOverride '*.corp.example'
$before = Settings
Start-Process $Setup '/S' -Wait
Start-Process "$dir\Naqaa.exe" '--tray'
Start-Sleep 3
Check 'nothing changes by itself' ((Settings) -eq $before)
Check 'Chrome is not on Tor yet' ((Browse 'https://check.torproject.org/api/ip') -match '"IsTor":false')

Want 1
Check 'the switch hides the browsers' (Until 150 { Hidden })
Check 'Chrome comes out of Tor' ((Browse 'https://check.torproject.org/api/ip') -match '"IsTor":true')

EndProc '--hide'
Check 'after a crash the tray icon brings it back' (Until 150 { (Proc '--hide') -and (Hidden) })
Check 'Chrome comes out of Tor again' ((Browse 'https://check.torproject.org/api/ip') -match '"IsTor":true')

Want 0
Check 'switching off restores the settings' (Until 10 { (Settings) -eq $before })
Check 'Chrome is back on its own address' ((Browse 'https://check.torproject.org/api/ip') -match '"IsTor":false')

Want 1
Check 'it can be switched on again' (Until 150 { Hidden })
EndProc '--tray'; EndProc '--hide'
$page = Browse 'https://check.torproject.org/api/ip'
"     Chrome says: $page"
Check 'without Naqaa nothing goes around the proxy' ($page -notmatch '"IsTor"' -and $page -match 'ERR_PROXY_CONNECTION_FAILED')
Start-Process "$dir\uninstall.exe" "/S _?=$dir" -Wait
Check 'removing Naqaa restores the settings' ((Settings) -eq $before)
Check 'and leaves no key behind' (-not (Test-Path $own))
