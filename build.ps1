<#
.SYNOPSIS
Builds Task Recorder into .\dist.

.DESCRIPTION
Needs Go and the .NET SDK, on the PATH or in .\.toolchain\go and
.\.toolchain\dotnet. The versions are in go.mod and window\global.json.

.PARAMETER Test
Also runs all tests that work on Windows.

.PARAMETER Package
Also makes the files of a release in .\dist\release. The first time, this
downloads the compiler of the setup program into .\.toolchain.

.PARAMETER Version
The version number of the programs. Only a release has one.
#>
[CmdletBinding()]
param(
    [switch]$Test,
    [switch]$Package,
    [ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version = '0.0.0'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

function Invoke-Tool([string]$Name, [string[]]$Arguments) {
    & $Name @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Name $($Arguments -join ' ') failed with exit code $LASTEXITCODE" }
}

# Returns the compiler of the setup program: the same one on every PC, checked by
# its hash, and only unpacked, not installed.
function Get-SetupCompiler {
    $release = '7.1.1'
    $hash = '8a5a6711c3766a6e5fb74f280ba0e3551e719ce94538d901fdbd1f8f9920b3f0'
    $folder = "$PSScriptRoot\.toolchain\innosetup-$release"
    if (-not (Test-Path "$folder\ISCC.exe")) {
        $download = "$PSScriptRoot\.toolchain\innosetup-$release.exe"
        New-Item -ItemType Directory -Force (Split-Path $download) | Out-Null
        $ProgressPreference = 'SilentlyContinue' # drawing it takes longer than the download
        Invoke-WebRequest "https://github.com/jrsoftware/issrc/releases/download/is-$($release.Replace('.', '_'))/innosetup-$release-x64.exe" -OutFile $download -UseBasicParsing
        if ((Get-FileHash $download -Algorithm SHA256).Hash -ne $hash) { throw "$download is not the file it should be" }
        $unpack = Start-Process $download '/PORTABLE=1', '/VERYSILENT', '/SUPPRESSMSGBOXES', '/CURRENTUSER', '/NOICONS', "/DIR=`"$folder`"" -PassThru -Wait
        if ($unpack.ExitCode -ne 0) { throw "Inno Setup could not be unpacked, exit code $($unpack.ExitCode)" }
        Remove-Item $download
    }
    "$folder\ISCC.exe"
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
    # Its icon and name for lists such as "Startup apps"
    Invoke-Tool go run, github.com/tc-hib/go-winres@v0.3.3, simply, --out, cmd/recorder/resources, --arch, amd64, --manifest, none, --icon, window/TaskRecorder/app.ico, --file-description, 'Task Recorder', --product-name, 'Task Recorder', --file-version, $Version, --product-version, $Version
    Invoke-Tool go build, -trimpath, -ldflags, "-s -w -H windowsgui -X main.version=$Version", -o, dist/TaskRecorderBackground.exe, ./cmd/recorder

    Write-Host 'Window'
    Push-Location window
    try {
        Invoke-Tool dotnet build, TaskRecorder/TaskRecorder.csproj, --configuration, Release, "-p:Version=$Version", --nologo, --verbosity, quiet
        Copy-Item TaskRecorder/bin/Release/net48/TaskRecorder.exe ../dist
        if ($Test) { Invoke-Tool dotnet test, TaskRecorder.Tests/TaskRecorder.Tests.csproj, --configuration, Release, --nologo }
    }
    finally { Pop-Location }
    if ($Test) { Invoke-Tool go test, ./... }

    if ($Package) {
        Write-Host 'An older version for setup\test.ps1, which gets its updates from there'
        Invoke-Tool go build, -trimpath, -ldflags, '-s -w -H windowsgui -X main.version=0.0.1 -X main.releases=http://localhost:48620/releases', -o, dist/test/TaskRecorderBackground.exe, ./cmd/recorder

        Write-Host 'Release'
        Remove-Item dist/release -Recurse -ErrorAction Ignore
        Invoke-Tool (Get-SetupCompiler) '/Qp', "/DVersion=$Version", setup/TaskRecorder.iss
        Compress-Archive dist/*.exe, LICENSE dist/release/TaskRecorder-Portable.zip
        Copy-Item install.ps1 dist/release
        $sums = Get-ChildItem dist/release | ForEach-Object { "$((Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower())  $($_.Name)" }
        $sums | Set-Content dist/release/SHA256SUMS.txt -Encoding ascii
    }

    Get-ChildItem dist -File -Recurse | Select-Object Name, Length
}
finally {
    foreach ($name in $before.Keys) { [Environment]::SetEnvironmentVariable($name, $before[$name]) }
    Pop-Location
}
