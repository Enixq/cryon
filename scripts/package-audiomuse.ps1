[CmdletBinding()]
param(
    [string]$ArchivePath
)

$ErrorActionPreference = 'Stop'
$repository = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($ArchivePath)) {
    $ArchivePath = Join-Path $repository 'build\third_party\AudioMuse-AI-amd64-windows.zip'
}
$ArchivePath = [IO.Path]::GetFullPath($ArchivePath)
$destination = [IO.Path]::GetFullPath((Join-Path $repository 'build\bin\AudioMuse-AI'))
$repositoryPrefix = $repository.TrimEnd('\') + '\'
if (-not $destination.StartsWith($repositoryPrefix, [StringComparison]::OrdinalIgnoreCase)) {
    throw "AudioMuse destination is outside the repository: $destination"
}
$patchMarker = Join-Path $destination 'AudioMuse-AI.exe.cryon-patched'
if (Test-Path -LiteralPath $patchMarker -PathType Leaf) {
    Write-Host "Using the patched AudioMuse runtime already present at $destination"
    exit 0
}
if (-not (Test-Path -LiteralPath $ArchivePath -PathType Leaf)) {
    Write-Warning "AudioMuse archive not found at $ArchivePath. Cryon will build without the bundled runtime."
    exit 0
}

$temporary = Join-Path (Split-Path -Parent $destination) ('.audiomuse-extract-' + [guid]::NewGuid().ToString('N'))
try {
    New-Item -ItemType Directory -Force -Path $temporary | Out-Null
    Expand-Archive -LiteralPath $ArchivePath -DestinationPath $temporary -Force
    $payload = Join-Path $temporary 'AudioMuse-AI'
    $runtimeExecutable = Join-Path $payload 'AudioMuse-AI.exe'
    if (-not (Test-Path -LiteralPath $runtimeExecutable -PathType Leaf)) {
        throw "AudioMuse-AI.exe was not found in the archive: $ArchivePath"
    }
    if (Test-Path -LiteralPath $destination) {
        Remove-Item -LiteralPath $destination -Recurse -Force
    }
    Move-Item -LiteralPath $payload -Destination $destination
    Write-Host "AudioMuse runtime packaged at $destination"
}
finally {
    if (Test-Path -LiteralPath $temporary) {
        Remove-Item -LiteralPath $temporary -Recurse -Force -ErrorAction SilentlyContinue
    }
}