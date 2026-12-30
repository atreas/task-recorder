<#
.SYNOPSIS
Checks, builds and publishes what is on main.

.DESCRIPTION
Installed copies update themselves to the release within hours.

The version is the one at the top of CHANGELOG.md. If that is already released,
it is the next patch, and the titles of the commits say what is new. If nothing
has changed that people install, this only pushes.

It needs what check.ps1 needs, and the GitHub CLI, on Windows or inside WSL.

.PARAMETER DryRun
Does everything except pushing and publishing, on any branch.
#>
[CmdletBinding()]
param([switch]$DryRun)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repository = 'atreas/task-recorder'
$shipped = 'cmd', 'internal', 'window', 'setup/TaskRecorder.iss', 'setup/*.png', 'install.ps1', 'build.ps1', 'go.mod', 'LICENSE',
':!window/TaskRecorder.Tests', ':!*_test.go', ':!*/testdata/*'

function Invoke-Git {
    git @args
    if ($LASTEXITCODE -ne 0) { throw "git $args failed with exit code $LASTEXITCODE" }
}

# Give it relative paths: the one inside WSL does not know C:\.
function Invoke-GitHub {
    if (Get-Command gh -ErrorAction Ignore) { gh @args } else { wsl.exe --cd $PSScriptRoot -e gh @args }
    if ($LASTEXITCODE -ne 0) { throw "gh $args failed with exit code $LASTEXITCODE" }
}

function Assert-Committed {
    if (Invoke-Git status --porcelain) { throw 'There are changes that are not committed.' }
}

# Returns the lines of the changelog about one version.
function Get-Change([string[]]$Changelog, [string]$Version) {
    $on = $false
    foreach ($line in $Changelog) {
        if ($line.StartsWith('## ')) { $on = $line.StartsWith("## $Version,") }
        elseif ($on) { $line }
    }
}

Push-Location $PSScriptRoot
try {
    Assert-Committed
    Invoke-Git fetch --quiet --tags origin
    if (-not $DryRun) {
        if ((Invoke-Git branch --show-current) -ne 'main') { throw 'Releases are made from main.' }
        if (Invoke-Git rev-list 'HEAD..origin/main') { throw 'GitHub has commits that are not here. Pull them first.' }
        Invoke-GitHub auth status | Out-Null # rather now than after all the work
    }

    $last = [version](Invoke-Git tag --list 'v[0-9]*' --sort=-version:refname | Select-Object -First 1).TrimStart('v')
    if (-not (Invoke-Git diff --name-only "v$last" HEAD '--' @shipped)) {
        Write-Host "Nothing that people install has changed since version $last, so this is no release."
        if (-not $DryRun) { Invoke-Git push --quiet origin main }
        return
    }

    $changelog = Get-Content CHANGELOG.md -Encoding UTF8
    $version = [version]($changelog | Select-String '^## (\d+\.\d+\.\d+),' | Select-Object -First 1).Matches[0].Groups[1].Value
    if ($version -gt $last) { $changes = Get-Change $changelog $version }
    else {
        $version = [version]::new($last.Major, $last.Minor, $last.Build + 1)
        $changes = Invoke-Git log --no-merges '--format=- %s' "v$last..HEAD" '--' @shipped
    }
    Write-Host "Version $version"

    & .\check.ps1
    & .\build.ps1 -Package -Version $version | Out-Host
    Assert-Committed # or the files would not be what the commit says

    $notes = (Get-Content .github/release-notes.md -Raw -Encoding UTF8).Replace('<!-- changelog -->', ($changes -join "`n").Trim())
    [IO.File]::WriteAllText("$PSScriptRoot\dist\release-notes.md", $notes) # UTF-8 without a mark at the start
    if ($DryRun) {
        Write-Host "Not published. The files are in dist\release, and what is new in dist\release-notes.md."
        return
    }

    Invoke-Git push --quiet origin main
    $files = Get-ChildItem dist/release | ForEach-Object { "dist/release/$($_.Name)" }
    Invoke-GitHub release create "v$version" --repo $repository --target (Invoke-Git rev-parse HEAD) --latest --title "Task Recorder $version" --notes-file dist/release-notes.md @files
}
finally { Pop-Location }
