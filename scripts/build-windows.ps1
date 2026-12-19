[CmdletBinding()]
param([string]$OutputName = 'Cryon2-cloud-profiles.exe')

$ErrorActionPreference = 'Stop'
if ([IO.Path]::GetFileName($OutputName) -ne $OutputName -or $OutputName -notlike '*.exe') {
    throw 'OutputName must be an executable filename without a directory.'
}
$repository = Split-Path -Parent $PSScriptRoot
Push-Location $repository
try {
    # Plain go build omits Wails production tags and creates an unusable GUI.
    & wails build -o $OutputName
    if ($LASTEXITCODE -ne 0) { throw 'Wails build failed.' }
    $builtFile = Join-Path $repository "build/bin/$OutputName"
    $buildMetadata = (& go version -m $builtFile) -join "`n"
    if ($LASTEXITCODE -ne 0 -or $buildMetadata -notmatch '-tags=.*desktop.*production') {
        throw 'The executable does not contain the required Wails production tags.'
    }
    $distribution = Join-Path $repository 'dist'
    New-Item -ItemType Directory -Path $distribution -Force | Out-Null
    Copy-Item -LiteralPath $builtFile -Destination (Join-Path $distribution $OutputName) -Force
    Write-Host "Built: $(Join-Path $distribution $OutputName)"
} finally {
    Pop-Location
}
