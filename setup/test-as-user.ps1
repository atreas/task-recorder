<#
.SYNOPSIS
Runs test.ps1 as a new user without administrator rights, like most people
have. GitHub itself runs everything as administrator.

.PARAMETER Published
See test.ps1.
#>
[CmdletBinding()]
param([string]$Published)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'This adds a user to the PC, so it only runs on GitHub.' }

$password = (New-Object Net.NetworkCredential '', "aA1!$([guid]::NewGuid())").SecurePassword
New-LocalUser ordinary -Password $password | Out-Null
Add-LocalGroupMember -SID S-1-5-32-545 -Member ordinary # Users

# The new process gets the variables of this one, so it has to find its own
# folders. The modules of PowerShell 7 are not for Windows PowerShell.
$command = @"
`$env:USERPROFILE = [Environment]::GetFolderPath('UserProfile')
`$env:APPDATA = [Environment]::GetFolderPath('ApplicationData')
`$env:LOCALAPPDATA = [Environment]::GetFolderPath('LocalApplicationData')
`$env:TEMP = `$env:TMP = "`$env:LOCALAPPDATA\Temp"
`$env:PSModulePath = "`$PSHOME\Modules"
New-Item `$env:TEMP -ItemType Directory -Force | Out-Null
& '$PSScriptRoot\test.ps1' -Published '$Published'
"@
$output = Join-Path $env:RUNNER_TEMP 'as-user'
$start = @{
    FilePath               = 'powershell.exe'
    ArgumentList           = "-NoProfile -ExecutionPolicy Bypass -EncodedCommand $([Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command)))"
    Credential             = New-Object pscredential ordinary, $password
    LoadUserProfile        = $true
    WorkingDirectory       = $env:SystemRoot
    RedirectStandardOutput = "$output.txt"
    RedirectStandardError  = "$output-errors.txt"
}
$test = Start-Process @start -PassThru
$null = $test.Handle # without it, there is no exit code
$ended = $test.WaitForExit(600000)
Get-Content "$output.txt", "$output-errors.txt"
if (-not $ended) { throw 'The test did not end.' }
if ($test.ExitCode -ne 0) { throw "The test failed with exit code $($test.ExitCode)" }
