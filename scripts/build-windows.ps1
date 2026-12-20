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
    $commandShimSource = Join-Path $repository 'internal/services/audiomuse/cmdshim/main.go'
    $commandShim = Join-Path $repository 'build/bin/CryonCmdShim.exe'
    & go build -o $commandShim $commandShimSource
    if ($LASTEXITCODE -ne 0) { throw 'AudioMuse command shim build failed.' }
    $audioMuseBridgePackager = Join-Path $PSScriptRoot 'package-audiomuse-bridge.ps1'
    & powershell -NoProfile -ExecutionPolicy Bypass -File $audioMuseBridgePackager
    if ($LASTEXITCODE -ne 0) { throw 'AudioMuse Local Bridge packaging failed.' }
    $audioMusePackager = Join-Path $PSScriptRoot 'package-audiomuse.ps1'
    & powershell -NoProfile -ExecutionPolicy Bypass -File $audioMusePackager
    if ($LASTEXITCODE -ne 0) { throw 'AudioMuse packaging failed.' }
    $builtFile = Join-Path $repository "build/bin/$OutputName"
    $buildMetadata = (& go version -m $builtFile) -join "`n"
    if ($LASTEXITCODE -ne 0 -or $buildMetadata -notmatch '-tags=.*desktop.*production') {
        throw 'The executable does not contain the required Wails production tags.'
    }
    $distribution = Join-Path $repository 'dist'
    New-Item -ItemType Directory -Path $distribution -Force | Out-Null
    Copy-Item -LiteralPath $builtFile -Destination (Join-Path $distribution $OutputName) -Force
    $bundledAudioMuse = Join-Path $repository 'build/bin/AudioMuse-AI'
    $distributionAudioMuse = Join-Path $distribution 'AudioMuse-AI'
    if (Test-Path -LiteralPath $bundledAudioMuse -PathType Container) {
        if (Test-Path -LiteralPath $distributionAudioMuse) {
            [System.IO.Directory]::Delete($distributionAudioMuse, $true)
        }
        Copy-Item -LiteralPath $bundledAudioMuse -Destination $distributionAudioMuse -Recurse -Force
    }
    Copy-Item -LiteralPath $commandShim -Destination (Join-Path $distribution 'CryonCmdShim.exe') -Force
    $bundledAudioMuseBridge = Join-Path $repository 'build/bin/AudioMuse-AI-Local-Bridge.exe'
    if (Test-Path -LiteralPath $bundledAudioMuseBridge -PathType Leaf) {
        Copy-Item -LiteralPath $bundledAudioMuseBridge -Destination (Join-Path $distribution 'AudioMuse-AI-Local-Bridge.exe') -Force
    }
    Write-Host "Built: $(Join-Path $distribution $OutputName)"
} finally {
    Pop-Location
}
