<#
.SYNOPSIS
Builds Task Recorder into .\dist.

.DESCRIPTION
Needs Go and the .NET SDK, on the PATH or in .\.toolchain\go and
.\.toolchain\dotnet. The versions are in go.mod and window\global.json.

.PARAMETER Test
Also runs all tests that work on Windows.

.PARAMETER Version
The version number of the window's program file.
#>
[CmdletBinding()]
param(
    [switch]$Test,
    [ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version = '1.0.0'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

function Invoke-Tool([string]$Name, [string[]]$Arguments) {
    & $Name @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Name $($Arguments -join ' ') failed with exit code $LASTEXITCODE" }
}

$before = @{}
function Set-BuildVariable([string]$Name, [string]$Value) {
    if (-not $before.ContainsKey($Name)) { $before[$Name] = [Environment]::GetEnvironmentVariable($Name) }
    [Environment]::SetEnvironmentVariable($Name, $Value)
}

Push-Location $PSScriptRoot
try {
    foreach ($folder in "$PSScriptRoot\.toolchain\go\bin", "$PSScriptRoot\.toolchain\dotnet") {
        if (Test-Path $folder) { Set-BuildVariable PATH "$folder;$env:PATH" }
    }
    if (Test-Path "$PSScriptRoot\.toolchain\dotnet") { Set-BuildVariable DOTNET_ROOT "$PSScriptRoot\.toolchain\dotnet" }
    Set-BuildVariable CGO_ENABLED 0
    New-Item -ItemType Directory -Force dist | Out-Null

    Write-Host 'Agent for WSL'
    Set-BuildVariable GOARCH amd64
    Set-BuildVariable GOOS linux
    Invoke-Tool go build, -trimpath, -ldflags, '-s -w', -o, internal/wsl/bin/tr-agent, ./cmd/wsl-agent

    Write-Host 'Recorder'
    Set-BuildVariable GOOS windows
    Invoke-Tool go build, -trimpath, -ldflags, '-s -w -H windowsgui', -o, dist/TaskRecorderBackground.exe, ./cmd/recorder

    Write-Host 'Window'
    Push-Location window
    try {
        Invoke-Tool dotnet build, TaskRecorder/TaskRecorder.csproj, --configuration, Release, "-p:Version=$Version", --nologo, --verbosity, quiet
        Copy-Item TaskRecorder/bin/Release/net48/TaskRecorder.exe ../dist
        if ($Test) { Invoke-Tool dotnet test, TaskRecorder.Tests/TaskRecorder.Tests.csproj, --configuration, Release, --nologo }
    }
    finally { Pop-Location }
    if ($Test) { Invoke-Tool go test, ./... }

    Get-ChildItem dist | Select-Object Name, Length
}
finally {
    foreach ($name in $before.Keys) { [Environment]::SetEnvironmentVariable($name, $before[$name]) }
    Pop-Location
}
