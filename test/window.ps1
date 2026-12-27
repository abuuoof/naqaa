# Checks that the window opens from the tray icon after an update, and that
# installing over a running window and tray icon works.
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Naqaa"
$data = "$env:ProgramData\Naqaa"
Add-Type @'
using System; using System.Text; using System.Runtime.InteropServices; using System.Collections.Generic;
public static class W {
  delegate bool P(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(P p, IntPtr l);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint p);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  public class Win { public IntPtr Handle; public uint Id; public string Class, Title; public bool Visible; }
  public static List<Win> All() { var r = new List<Win>(); EnumWindows((h, l) => { uint p; GetWindowThreadProcessId(h, out p);
    var c = new StringBuilder(200); var t = new StringBuilder(200); GetClassName(h, c, 200); GetWindowText(h, t, 200);
    r.Add(new Win { Handle = h, Id = p, Class = c.ToString(), Title = t.ToString(), Visible = IsWindowVisible(h) }); return true; }, IntPtr.Zero); return r; }
}
'@
function Ours { $ids = @(Get-Process Naqaa -ErrorAction SilentlyContinue).Id; [W]::All() | Where-Object { $_.Id -in $ids } }
function Show($what) {
  "---- $what"
  Get-CimInstance Win32_Process -Filter "Name='Naqaa.exe'" | Format-Table ProcessId, ParentProcessId, SessionId, CreationDate, CommandLine -AutoSize | Out-String -Width 200
  Ours | Format-Table Id, Handle, Visible, Class, Title -AutoSize | Out-String -Width 200
  Get-ChildItem $data | Format-Table Name, Length, LastWriteTime | Out-String
  Get-Content "$data\naqaa.log", "$data\naqaa-app.log", "$env:LOCALAPPDATA\Naqaa\naqaa-app.log" -ErrorAction SilentlyContinue
}
function Until($seconds, [scriptblock]$test) { foreach ($i in 1..($seconds * 2)) { if (& $test) { return $true }; Start-Sleep -Milliseconds 500 }; $false }
function Window { [bool](Ours | Where-Object { $_.Visible -and $_.Class -ne 'SystrayClass' -and $_.Title }) }
function Tray { [bool](Ours | Where-Object Class -eq 'SystrayClass') }
function Restarted($window) { # as after an update
  Stop-Service Naqaa
  Get-Process Naqaa -ErrorAction SilentlyContinue | Stop-Process -Force
  $v = (Get-Item $Setup).VersionInfo.FileVersion.Trim()
  "{`"version`":`"$v`",`"tries`":1,`"window`":$window,`"started`":true}" | Set-Content "$data\update.json"
  Start-Service Naqaa
}
$failed = @()
function Check($what, $ok) { if ($ok) { "ok   $what" } else { "FAILED: $what"; $script:failed += $what; Show $what } }

"session $((Get-Process -Id $PID).SessionId), user $env:USERNAME"
function CloseWindow {
  Ours | Where-Object Class -eq 'webview' | ForEach-Object { [W]::PostMessage($_.Handle, 0x10, 0, 0) | Out-Null }
  if (-not (Until 10 { -not (Window) })) { throw 'the window does not close' }
}
function Icon($message, $w, $l) {
  $t = Ours | Where-Object Class -eq 'SystrayClass' | Select-Object -First 1
  if ($t) { [W]::PostMessage($t.Handle, $message, $w, $l) | Out-Null }
}

Start-Process $Setup '/S' -Wait
Start-Process "$dir\Naqaa.exe"
Check 'started by hand, the window opens' (Until 30 { Window })
Check 'and brings the tray icon with it' (Until 10 { Tray })

# With the window closed, an update brings back the icon only.
Restarted 'false'
Check 'the tray icon is back after an update' (Until 20 { Tray })
Start-Sleep 3
Icon 0x401 0 0x202 # a click on the icon
Check 'a click on the icon opens the window' (Until 30 { Window })
CloseWindow
Icon 0x111 3 0 # the third entry of its menu: open
Check 'the menu opens the window' (Until 30 { Window })

$p = Start-Process $Setup '/S' -Wait -PassThru
Check 'setup works while window and icon are running' ($p.ExitCode -eq 0 -and (Get-Service Naqaa).Status -eq 'Running')
Restarted 'true'
Check 'the window is back after an update' (Until 30 { Window })
Check 'the tray icon is back with it' (Until 10 { Tray })

# Something else, such as an antivirus, may hold the program file for a while.
$hold = [IO.File]::Open("$dir\Naqaa.exe", 'Open', 'Read', 'Read')
$p = Start-Process $Setup '/S' -PassThru
$null = $p.Handle # or there is no exit code later
Start-Sleep 8
$hold.Close()
Check 'setup waits for a locked program file' ($p.WaitForExit(60000) -and $p.ExitCode -eq 0 -and (Get-Service Naqaa).Status -eq 'Running')

# An update that fails gives back what it closed.
Stop-Service Naqaa
Get-Process Naqaa -ErrorAction SilentlyContinue | Stop-Process -Force
'{"version":"99.0.0","tries":2,"window":true,"started":true}' | Set-Content "$data\update.json"
Start-Service Naqaa
Check 'the window is back after a failed update' (Until 30 { Window })
Check 'the tray icon is back after a failed update' (Until 10 { Tray })

Start-Process "$dir\uninstall.exe" "/S _?=$dir" -Wait
if ($failed) { throw "$($failed.Count) checks failed" }
