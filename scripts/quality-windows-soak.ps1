param(
    [ValidateRange(60,43200)][int]$Seconds = 21600,
    [ValidatePattern('^[a-z0-9-]+$')][string]$RunName = 'windows'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$output = Join-Path $root 'build\quality-phase2'
$binary = Join-Path $output 'windows-soak.test.exe'
$memory = Join-Path $output "$RunName-$Seconds-memory.jsonl"
$processMetrics = Join-Path $output "$RunName-$Seconds-processes.jsonl"
$result = Join-Path $output "$RunName-$Seconds-result.json"
foreach ($path in @($memory,$processMetrics,$result)) {
    if (Test-Path -LiteralPath $path) { throw "Preserve the previous run before restarting: $path" }
}
$env:CRYON_EXTENDED_SOAK_SECONDS = [string]$Seconds
$env:CRYON_SOAK_MUSIC = Join-Path $output 'SoundHelix-Song-1.mp3'
$env:CRYON_SOAK_OUTPUT = $memory
$env:CRYON_MPV_PATH = 'C:\Program Files\MPV Player\mpv.exe'
$begin = [DateTime]::UtcNow
$process = Start-Process -FilePath $binary -ArgumentList '-test.run=^TestLiveMPVExtendedSoak$','-test.v','-test.timeout=13h' -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $output "$RunName-$Seconds.out.log") -RedirectStandardError (Join-Path $output "$RunName-$Seconds.err.log")
@{startUtc=$begin.ToString('o');pid=$process.Id;seconds=$Seconds;head=(& git -C $root rev-parse HEAD);binarySHA256=(Get-FileHash $binary -Algorithm SHA256).Hash} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $output "$RunName-$Seconds-start.json") -Encoding utf8
while (-not $process.HasExited) {
    $snapshot = @()
    $ids = @($process.Id)
    # A sampled IPC pid may already belong to the previous track. Query current
    # children of this exact test host instead of sampling a stale process id.
    $ids += @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($process.Id)" | ForEach-Object ProcessId)
    foreach ($processId in $ids) {
        $live = Get-Process -Id $processId -ErrorAction SilentlyContinue
        if ($live) { $snapshot += @{pid=$processId;name=$live.ProcessName;rssBytes=$live.WorkingSet64;privateBytes=$live.PrivateMemorySize64;cpuSeconds=$live.CPU;threads=$live.Threads.Count;handles=$live.HandleCount} }
    }
    @{elapsedSeconds=([DateTime]::UtcNow-$begin).TotalSeconds;processes=$snapshot} | ConvertTo-Json -Compress -Depth 4 | Add-Content -LiteralPath $processMetrics -Encoding utf8
    Start-Sleep -Seconds 30
    $process.Refresh()
}
$process.WaitForExit()
@{startUtc=$begin.ToString('o');endUtc=[DateTime]::UtcNow.ToString('o');seconds=$Seconds;exitCode=$process.ExitCode;head=(& git -C $root rev-parse HEAD)} | ConvertTo-Json | Set-Content -LiteralPath $result -Encoding utf8
