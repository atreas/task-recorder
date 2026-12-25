<#
.SYNOPSIS
Installs Task Recorder on this PC, or updates it.

.DESCRIPTION
In any terminal:

    powershell.exe -c "irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1 | iex"

This downloads the setup program of the latest release, checks it against the
published checksum, and runs it without a window or a question. It installs for
the current user and needs no administrator rights. Running it again updates
Task Recorder; the history and the settings stay.

.PARAMETER Startup
On or Off: whether Task Recorder starts when this user signs in to Windows.
Without it, a first installation turns it on, and an update leaves it as it is.

    powershell.exe -c "& ([scriptblock]::Create((irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1))) -Startup Off"
#>
param([string]$Startup) # ValidateSet would fail in iex

& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # drawing it slows downloads down a lot

    $source = 'https://github.com/atreas/task-recorder/releases/latest/download'

    if ($Startup -notin '', 'On', 'Off') { throw '-Startup can be On or Off.' }
    if ($env:OS -ne 'Windows_NT') {
        throw 'Task Recorder is a Windows program. Inside WSL, run this with powershell.exe, so that it installs on the Windows side.'
    }
    if ('AMD64' -notin $env:PROCESSOR_ARCHITECTURE, $env:PROCESSOR_ARCHITEW6432) {
        throw "Task Recorder needs a PC with a 64-bit Intel or AMD processor. This one is $env:PROCESSOR_ARCHITECTURE."
    }

    $temp = [IO.Path]::GetTempPath()
    $folder = Join-Path $temp "TaskRecorder-$([guid]::NewGuid())"
    $setup = Join-Path $folder 'TaskRecorder-Setup.exe'
    $sums = Join-Path $folder 'SHA256SUMS.txt'
    $log = Join-Path $temp 'TaskRecorder-Setup.log'
    $null = New-Item -ItemType Directory $folder
    try {
        Write-Host 'Downloading Task Recorder...'
        Invoke-WebRequest "$source/TaskRecorder-Setup.exe" -OutFile $setup -UseBasicParsing
        Invoke-WebRequest "$source/SHA256SUMS.txt" -OutFile $sums -UseBasicParsing
        # Get-FileHash is missing where the module path of PowerShell 7 was passed on to 5.1.
        $hash = -join ([Security.Cryptography.SHA256]::Create().ComputeHash([IO.File]::ReadAllBytes($setup)) | ForEach-Object { $_.ToString('x2') })
        if (-not (Select-String -LiteralPath $sums -SimpleMatch "$hash  TaskRecorder-Setup.exe" -Quiet)) {
            throw 'The download does not match its published checksum, so nothing was installed. Please try again.'
        }

        Write-Host 'Installing...'
        $options = '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/LOG=`"$log`""
        if ($Startup -eq 'On') { $options += '/MERGETASKS="startup"' }
        if ($Startup -eq 'Off') { $options += '/MERGETASKS="!startup"' }
        # Start-Process -Wait would also wait for the recorder, which does not end.
        $process = Start-Process $setup $options -PassThru
        $null = $process.Handle # without it, there is no exit code
        $process.WaitForExit()
        if ($process.ExitCode -eq 7) {
            throw 'The running Task Recorder did not end. Right-click its four bars in the notification area, choose "Quit and stop recording", and try again.'
        }
        if ($process.ExitCode -ne 0) { throw "The setup program failed with exit code $($process.ExitCode). $log says why." }
    }
    finally {
        Remove-Item $folder -Recurse -Force -ErrorAction SilentlyContinue
    }

    # The recorder writes this file when it is ready, and deletes it when it ends.
    $data = Join-Path $env:LOCALAPPDATA 'TaskRecorder'
    $recording = $false
    for ($i = 0; -not $recording -and $i -lt 50; $i++) {
        Start-Sleep -Milliseconds 200
        $address = Get-Content "$data\connect.json" -Raw -ErrorAction SilentlyContinue | ConvertFrom-Json
        $recording = $address -and (Get-Process -Id $address.pid -ErrorAction SilentlyContinue).Name -eq 'TaskRecorderBackground'
    }
    if (-not $recording) {
        throw "Task Recorder is installed, but it did not start. The last lines of $data\recorder.log may say why."
    }
    $windows = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
    $installed = Get-ItemProperty "$windows\Uninstall\io.github.atreas.task-recorder_is1"
    $starts = Get-ItemProperty "$windows\Run" -Name TaskRecorder -ErrorAction SilentlyContinue
    Write-Host @"

Task Recorder $($installed.DisplayVersion) is installed and recording.

  Open it       Click the four small bars in the notification area. Windows may
                hide them behind the arrow. Or use the Start menu.
  With Windows  $(if ($starts) { 'It starts when you sign in.' } else { 'It does not start by itself.' }) "Alerts and settings" changes that.
  Remove it     Settings > Apps, or $($installed.QuietUninstallString)
"@
}
