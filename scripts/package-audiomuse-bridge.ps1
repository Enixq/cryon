[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$repository = Split-Path -Parent $PSScriptRoot
$source = Join-Path $repository 'third_party\AudioMuse-AI-Local-Bridge'
$output = Join-Path $repository 'build\bin\AudioMuse-AI-Local-Bridge.exe'

if (-not (Test-Path -LiteralPath (Join-Path $source 'main.go') -PathType Leaf)) {
    Write-Warning "AudioMuse Local Bridge sources not found at $source. Cryon will build without the bundled bridge."
    exit 0
}

New-Item -ItemType Directory -Path (Split-Path -Parent $output) -Force | Out-Null
Push-Location $source
try {
    & go build -ldflags '-X main.version=cryon-bundled' -o $output .
    if ($LASTEXITCODE -ne 0) {
        throw 'AudioMuse Local Bridge build failed.'
    }
} finally {
    Pop-Location
}

Write-Host "AudioMuse Local Bridge packaged at $output"
