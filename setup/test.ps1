<#
.SYNOPSIS
Installs, updates and removes Task Recorder for real, with the commands from
the documentation.

.DESCRIPTION
Run "build.ps1 -Package -Version 1.2.3" first. This is meant for a clean PC or a
virtual machine. It refuses to run where Task Recorder is installed, because it
would remove it.

.PARAMETER Published
The tag of the latest release, such as v1.2.3, to install that from GitHub
instead of .\dist\release.
#>
[CmdletBinding()]
param([string]$Published)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repository = Split-Path $PSScriptRoot
$release = "$repository\dist\release"
$github = 'https://github.com/atreas/task-recorder/releases/latest/download'
$address = if ($Published) { $github } else { 'http://localhost:48620' }
$programs = "$env:LOCALAPPDATA\Programs\TaskRecorder"
$data = "$env:LOCALAPPDATA\TaskRecorder"
$shortcut = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Task Recorder.lnk"
$windows = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$registration = "$windows\Uninstall\io.github.atreas.task-recorder_is1"
$startupSwitch = "$windows\Explorer\StartupApproved\Run"

if ((Test-Path $registration) -or (Test-Path $programs) -or (Test-Path $data) -or (Get-Process TaskRecorder*)) {
    throw 'Task Recorder is on this PC. This test would remove it.'
}

$version = if (-not $Published) { (Get-Item "$repository\dist\TaskRecorder.exe").VersionInfo.FileVersion -replace '\.0$' }
if ($version -eq '0.0.0') { throw 'Please build it with a version, such as "build.ps1 -Package -Version 1.2.3".' }

$failures = 0
function Assert-That([string]$What, [bool]$IsTrue) {
    Write-Host "  $(if ($IsTrue) { 'ok    ' } else { 'WRONG ' }) $What"
    if (-not $IsTrue) { $script:failures++ }
}

# Finds a command in the documentation and runs it as it stands there, except
# for where it gets everything from.
function Invoke-Documented([string]$File, [string]$Like, [string]$From = $address) {
    $command = Get-Content "$repository\$File" | Where-Object { $_ -like $Like } | Select-Object -First 1
    if (-not $command) { throw "$File has no command like $Like" }
    $output = @() # stays like this if the command says nothing
    cmd /c "$($command.Trim().Replace($github, $From)) 2>&1" | Tee-Object -Variable output | Out-Host
    [pscustomobject]@{ Succeeded = $LASTEXITCODE -eq 0; Output = $output -join "`n" }
}

$install = 'README.md', 'powershell.exe -c "irm *'
$installOff = 'AGENTS.md', 'powershell.exe -c "*-Startup Off -Updates Off"'
$remove = 'AGENTS.md', 'powershell.exe -c "*QuietUninstallString*'

function Get-Recorder { @(Get-Process TaskRecorderBackground -ErrorAction Ignore) }

function Get-StartupEntry { Get-ItemProperty "$windows\Run" -Name TaskRecorder -ErrorAction Ignore | ForEach-Object TaskRecorder }

function Invoke-Recorder([string]$Path, [hashtable]$Body) {
    $connect = Get-Content "$data\connect.json" -Raw | ConvertFrom-Json
    $request = @{ Uri = "http://127.0.0.1:$($connect.port)/api/$Path"; Headers = @{ 'X-Task-Recorder' = $connect.key } }
    if ($Body) { $request += @{ Method = 'Post'; Body = ConvertTo-Json $Body } }
    Invoke-RestMethod @request
}

# The beginning of the name of the oldest file says when it was begun. It stays
# the same when the file is finished.
function Get-Beginning { Get-ChildItem "$data\history" -File | Sort-Object Name | Select-Object -First 1 | ForEach-Object { $_.Name -replace '^(.*?_\d+)_.*', '$1' } }

function Test-Beginning([string]$Name) { [bool]($Name -and (Get-ChildItem "$data\history" -File -Filter "${Name}_*")) }

function Wait-Removal { for ($i = 0; (Test-Path $programs) -and $i -lt 100; $i++) { Start-Sleep -Milliseconds 100 } }

# Stands in for GitHub. Like there, no type says that a script is text.
$server = if (-not $Published) {
    Start-Job {
        $listener = New-Object Net.HttpListener
        $listener.Prefixes.Add("$using:address/")
        $listener.Start()
        while ($true) {
            $request = $listener.GetContextAsync()
            while (-not $request.Wait(200)) { } # one long wait could not be stopped
            $context = $request.Result
            $folder, $name = $context.Request.Url.LocalPath -split '/(?=[^/]*$)'
            if (Test-Path "$using:release\$name" -PathType Leaf) {
                $bytes = [IO.File]::ReadAllBytes("$using:release\$name")
                if ($name -eq 'install.ps1') {
                    $script = [Text.Encoding]::ASCII.GetString($bytes).Replace($using:github, "$using:address$folder")
                    $bytes = [Text.Encoding]::ASCII.GetBytes($script)
                }
                if ($name -like '*.exe' -and $folder -eq '/damaged') { $bytes[1000] = $bytes[1000] -bxor 1 }
                $context.Response.ContentType = 'application/octet-stream'
                $context.Response.OutputStream.Write($bytes, 0, $bytes.Length)
            }
            elseif ($name -eq 'latest') { $context.Response.Redirect("$using:address/releases/tag/v$using:version") }
            else { $context.Response.StatusCode = 404 }
            $context.Response.Close()
        }
    }
}
try {
    # The server takes a moment to start.
    for ($i = 1; $true; $i++) {
        try { Invoke-WebRequest "$address/SHA256SUMS.txt" -UseBasicParsing | Out-Null; break }
        catch { if ($i -eq 50) { throw } else { Start-Sleep -Milliseconds 200 } }
    }

    if (-not $Published) {
        Write-Host 'A damaged download'
        $result = Invoke-Documented @install "$address/damaged"
        Assert-That 'is refused for its checksum' (-not $result.Succeeded -and $result.Output -like '*does not match its published checksum*')
        Assert-That 'and nothing is installed' (-not (Test-Path $programs))
    }

    Write-Host 'First installation'
    Assert-That 'succeeds' (Invoke-Documented @install).Succeeded
    Assert-That 'one recorder runs, from its folder' ((Get-Recorder).Path -eq "$programs\TaskRecorderBackground.exe")
    Assert-That 'it is in the Start menu' (Test-Path $shortcut)
    Assert-That 'Windows lists it with its version' ("$((Get-ItemProperty $registration).DisplayVersion).0" -eq (Get-Item "$programs\TaskRecorder.exe").VersionInfo.FileVersion)
    if ($Published) { Assert-That "which is $Published" ("v$((Get-ItemProperty $registration).DisplayVersion)" -eq $Published) }
    Assert-That 'it starts at sign-in' ((Get-StartupEntry) -eq "`"$programs\TaskRecorderBackground.exe`" --background")
    Assert-That 'and knows it' (Invoke-Recorder status).autostart
    Assert-That 'it installs updates by itself' (Invoke-Recorder status).updates

    if (-not $Published) {
        Write-Host 'Update by itself'
        # An administrator gets the window as well, and updates wait until it is closed.
        Get-Process TaskRecorder* | Stop-Process -Force
        for ($i = 1; $true; $i++) { # Windows needs a moment to let go of the file
            try { Copy-Item "$repository\dist\test\TaskRecorderBackground.exe" $programs; break }
            catch { if ($i -eq 50) { throw } else { Start-Sleep -Milliseconds 200 } }
        }
        Start-Process "$programs\TaskRecorderBackground.exe" '--background'
        Start-Sleep 5
        $old = (Get-FileHash "$programs\TaskRecorderBackground.exe").Hash
        $obstacle = New-Item "$data\connect.json.new" -ItemType Directory # no recorder can start now
        $result = Invoke-Documented @install
        Assert-That 'if the new version does not start, the update fails' (-not $result.Succeeded -and $result.Output -like '*the one before is back*')
        Assert-That 'and the older version is back' ((Get-FileHash "$programs\TaskRecorderBackground.exe").Hash -eq $old)
        Start-Sleep 5 # Explorer can take a while to start the older one, which fails too
        Remove-Item $obstacle
        Get-Process TaskRecorder* | Stop-Process -Force
        Start-Process "$programs\TaskRecorderBackground.exe" '--background'
        Start-Sleep 5
        Assert-That 'an older version runs' ((Invoke-Recorder status).version -eq '0.0.1')
        $history = Get-Beginning
        $current = $null
        for ($i = 0; $current -ne $version -and $i -lt 120; $i++) {
            Start-Sleep 1
            $current = try { (Invoke-Recorder status).version } catch { 'none' } # while it is being replaced
        }
        Assert-That 'after a while it is the latest' ($current -eq $version)
        Assert-That 'one recorder runs' (@(Get-Recorder).Count -eq 1)
        Assert-That 'and no window has opened' (-not (Get-Process TaskRecorder -ErrorAction Ignore))
        Assert-That 'the history is kept' (Test-Beginning $history)
        Assert-That 'it still starts at sign-in' (Invoke-Recorder status).autostart
        Get-Content "$data\recorder.log" -Tail 5 | Out-Host
    }

    Write-Host 'Update, after both choices were turned off in the program, with the window open'
    Invoke-Recorder settings @{ autostart = $false; updates = $false } | Out-Null
    Start-Process "$programs\TaskRecorder.exe"
    $window = @(Get-Process TaskRecorder)
    $before = (Get-Recorder).Id
    $history = Get-Beginning
    Assert-That 'succeeds' (Invoke-Documented @install).Succeeded
    Assert-That 'the window was closed' (-not ($window | Where-Object { -not $_.HasExited }))
    Assert-That 'one new recorder runs' (@(Get-Recorder).Count -eq 1 -and (Get-Recorder).Id -ne $before)
    Assert-That 'the history is kept' (Test-Beginning $history)
    Assert-That 'it still does not start at sign-in' (-not (Get-StartupEntry))
    Assert-That 'nor installs updates by itself' ((Invoke-Recorder status).updates -eq $false)

    Write-Host 'Update, after it was turned on in the program and off in Task Manager'
    Invoke-Recorder settings @{ autostart = $true } | Out-Null
    Assert-That 'the program knows the first' (Invoke-Recorder status).autostart
    New-Item $startupSwitch -Force | Out-Null
    Set-ItemProperty $startupSwitch TaskRecorder ([byte[]](3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0))
    Assert-That 'and the second' (-not (Invoke-Recorder status).autostart)
    Assert-That 'succeeds' (Invoke-Documented @install).Succeeded
    Assert-That 'it still does not start at sign-in' (-not (Invoke-Recorder status).autostart)

    Write-Host 'Update and removal while the program cannot be replaced, as if it did not end'
    $held = [IO.File]::Open("$programs\TaskRecorderBackground.exe", 'Open', 'Read', 'Read')
    try {
        $result = Invoke-Documented @install
        Assert-That 'the update fails and says why' (-not $result.Succeeded -and $result.Output -like '*did not end*')
        Start-Sleep 5
        Assert-That 'the recording goes on' (@(Get-Recorder).Count -eq 1)
        Assert-That 'so does the removal' (-not (Invoke-Documented @remove).Succeeded)
        Assert-That 'and everything is still there' ((Test-Path $registration) -and (Test-Path $shortcut) -and (Test-Path "$programs\TaskRecorder.exe"))
    }
    finally { $held.Dispose() }

    Write-Host 'Removal'
    Assert-That 'succeeds' (Invoke-Documented @remove).Succeeded
    Wait-Removal
    Assert-That 'the programs are gone' (-not (Test-Path $programs))
    Assert-That 'nothing runs' (-not (Get-Process TaskRecorder*))
    Assert-That 'nor is there a choice in the registry' (-not (Test-Path HKCU:\Software\TaskRecorder))
    Assert-That 'neither the Start menu nor Windows lists it' (-not (Test-Path $shortcut) -and -not (Test-Path $registration))
    Assert-That 'the history is kept' (Test-Beginning $history)

    Write-Host 'Installation without both choices'
    Assert-That 'succeeds' (Invoke-Documented @installOff).Succeeded
    Assert-That 'it does not start at sign-in' (-not (Get-StartupEntry))
    Assert-That 'nor installs updates by itself' ((Invoke-Recorder status).updates -eq $false)
    Invoke-Recorder settings @{ autostart = $true } | Out-Null
    Invoke-Documented @remove | Out-Null
    Wait-Removal
    Assert-That 'turned on later, the entry is removed all the same' (-not (Get-StartupEntry))
}
finally {
    if ($server) { Remove-Job $server -Force }
}
if ($failures) { throw "$failures checks failed" }
