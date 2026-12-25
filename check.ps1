<#
.SYNOPSIS
Runs every check of this project, all at the same time.

.DESCRIPTION
Run this before you push to main: a push there is a release, and GitHub only
builds and publishes it. It needs what build.ps1 needs, and WSL 2 for the tests
of the agent. The first time, it downloads the tools into .\.toolchain.

It does not install Task Recorder. setup\test.ps1 does that, on a PC without it.
#>
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$modules = "$PSScriptRoot\.toolchain\modules"
$tools = "$PSScriptRoot\.toolchain\bin"

$prepare = {
    # A tool that fails ends the check. What it writes to stderr does not.
    function Invoke-Tool([string]$Name, [string[]]$Arguments) {
        $ErrorActionPreference = 'Continue'
        & $Name @Arguments 2>&1 | ForEach-Object { "$_" }
        if ($LASTEXITCODE -ne 0) { throw "$Name $($Arguments -join ' ') failed with exit code $LASTEXITCODE" }
    }
}
. $prepare

$checks = [ordered]@{
    'Recorder'        = {
        Invoke-Tool go vet, ./...
        Invoke-Tool go test, ./...
    }
    'Agent, in WSL'   = {
        $env:GOOS = 'linux'
        Invoke-Tool go vet, ./...
        Invoke-Tool go test, -c, -o, .toolchain/linux/, ./...
        foreach ($folder in go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./... | Where-Object { $_ }) {
            Invoke-Tool wsl.exe --cd, $folder, -e, sh, -c, "../../.toolchain/linux/$(Split-Path $folder -Leaf).test"
        }
    }
    'Window'          = {
        Set-Location window
        Invoke-Tool dotnet tool, restore
        Invoke-Tool dotnet csharpier, check, .
        Invoke-Tool dotnet test, TaskRecorder.Tests/TaskRecorder.Tests.csproj, --configuration, Release, --nologo
    }
    'Fuzz tests'      = {
        # What reads files and messages, and what hides secrets
        foreach ($test in ('FuzzReadSegment', './internal/history'), ('FuzzParse', './internal/agentproto'), ('FuzzCommand', './internal/redact')) {
            Invoke-Tool go test, -run, '^$', -fuzz, $test[0], -fuzztime, 10s, -fuzzminimizetime, 1s, -parallel, 4, $test[1]
        }
    }
    'Formatting'      = {
        $files = go run cmd/gofmt -l cmd internal
        if ($LASTEXITCODE -ne 0 -or $files) { throw "gofmt would change $files" }
    }
    'Secrets'         = { Invoke-Tool gitleaks git, --redact, --no-banner, . }
    'Workflows'       = { Invoke-Tool actionlint }
    'Mistakes'        = {
        foreach ($env:GOOS in 'windows', 'linux') { Invoke-Tool staticcheck ./... }
    }
    'Vulnerabilities' = {
        foreach ($env:GOOS in 'windows', 'linux') { Invoke-Tool govulncheck ./... }
    }
    # Left out, because they flag what this program is for:
    #   G103  unsafe: how Go calls the Windows API
    #   G104  unchecked errors: staticcheck and review cover the ones that matter
    #   G115  integer conversions: sizes and counters from the system, all far below the limits
    #   G204  starting programs: wsl.exe and our own files, with full paths
    #   G304, G703  opening files by variable: /proc and the history folder
    'Risky code'      = {
        Invoke-Tool gosec '-quiet', '-exclude=G103,G104,G115,G204,G304,G703', ./cmd/..., ./internal/...
        $env:GOOS = 'linux'
        Invoke-Tool gosec '-quiet', '-exclude=G103,G104,G115,G204,G304,G703', ./cmd/wsl-agent/...
    }
    # Left out, because these scripts talk to a person, and because a helper or
    # a parameter that a nested block uses is no mistake.
    'Scripts'         = {
        Import-Module "$using:modules\PSScriptAnalyzer"
        $found = Get-ChildItem *.ps1, setup/*.ps1 | ForEach-Object {
            Invoke-ScriptAnalyzer $_.FullName -Severity Warning, Error -ExcludeRule PSAvoidUsingWriteHost, PSUseShouldProcessForStateChangingFunctions, PSReviewUnusedParameter
        }
        $found | ForEach-Object { "$($_.ScriptName):$($_.Line) $($_.Message)" }
        if ($found) { throw 'PSScriptAnalyzer has found something' }
    }
}

$before = $env:PATH, $env:DOTNET_ROOT
Push-Location $PSScriptRoot
try {
    foreach ($folder in "$PSScriptRoot\.toolchain\go\bin", "$PSScriptRoot\.toolchain\dotnet", $tools) {
        if ((Test-Path $folder) -or $folder -eq $tools) { $env:PATH = "$folder;$env:PATH" }
    }
    if (Test-Path "$PSScriptRoot\.toolchain\dotnet") { $env:DOTNET_ROOT = "$PSScriptRoot\.toolchain\dotnet" }

    $env:GOBIN = $tools
    foreach ($tool in 'honnef.co/go/tools/cmd/staticcheck@v0.8.2', 'golang.org/x/vuln/cmd/govulncheck@v1.11.0', 'github.com/securego/gosec/v2/cmd/gosec@v2.31.0',
        'github.com/zricethezav/gitleaks/v8@v8.30.1', 'github.com/rhysd/actionlint/cmd/actionlint@v1.7.7') {
        Invoke-Tool go install, $tool
    }
    if (-not (Test-Path "$modules\PSScriptAnalyzer")) {
        New-Item $modules -ItemType Directory -Force | Out-Null
        Save-Module PSScriptAnalyzer $modules -RequiredVersion 1.24.0
    }

    $jobs = foreach ($name in $checks.Keys) {
        $body = [scriptblock]::Create("`$ErrorActionPreference = 'Stop'; Set-Location `$using:PSScriptRoot; $($checks[$name])")
        Start-Job -Name $name -InitializationScript $prepare -ScriptBlock $body
    }
    $failed = foreach ($job in $jobs) {
        $output = $job | Wait-Job | Receive-Job -ErrorAction SilentlyContinue
        if ($job.State -eq 'Completed') { Write-Host "ok      $($job.Name)"; continue }
        Write-Host "FAILED  $($job.Name)" -ForegroundColor Red
        $output | Out-Host
        Write-Host $job.ChildJobs[0].JobStateInfo.Reason.Message -ForegroundColor Red
        $job.Name
    }
    if ($failed) { throw "Not ready to push: $($failed -join ', ')" }
}
finally {
    Get-Job | Where-Object { $_.Name -in $checks.Keys } | Remove-Job -Force
    $env:PATH, $env:DOTNET_ROOT = $before
    $env:GOBIN = $null
    Pop-Location
}
