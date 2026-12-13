param(
    [ValidateRange(60,43200)][int]$Seconds = 21600,
    [switch]$AttachExisting,
    [string]$Serial = 'emulator-5554',
    [ValidatePattern('^[a-z0-9-]+$')][string]$RunName = 'android'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$output = Join-Path $root 'build\quality-phase2'
$adb = Join-Path $env:LOCALAPPDATA 'Android\Sdk\platform-tools\adb.exe'
$package = 'ru.cryon.app.yandextest'
$remote = "/sdcard/Android/data/$package/files/quality-phase2-memory-$Seconds.jsonl"
$memory = Join-Path $output "$RunName-$Seconds-memory.jsonl"
$metrics = Join-Path $output "$RunName-$Seconds-processes.jsonl"
$result = Join-Path $output "$RunName-$Seconds-result.json"
$manifest = Join-Path $output "$RunName-$Seconds-start.json"
$stdout = Join-Path $output "$RunName-$Seconds.out.log"
$stderr = Join-Path $output "$RunName-$Seconds.err.log"
foreach ($path in $(if ($AttachExisting) { @($result) } else { @($memory,$metrics,$result,$manifest,$stdout,$stderr) })) {
    if (Test-Path -LiteralPath $path) { throw "Preserve the previous run before restarting: $path" }
}
$begin = [DateTime]::UtcNow
$arguments = @('-s',$Serial,'shell','am','instrument','-r','-w','-e','class','ru.cryon.app.BackgroundPlaybackTest#extendedMixedPlaybackSoak','-e','cryonExtendedSoakSeconds',[string]$Seconds,'-e','cryonMusicFile','/data/local/tmp/cryon-phase2-music.mp3','-e','timeout_msec','46800000',"$package.test/androidx.test.runner.AndroidJUnitRunner")
if ($AttachExisting) {
    $start = Get-Content -LiteralPath $manifest -Raw | ConvertFrom-Json
    if ($start.serial -and $start.serial -ne $Serial) { throw 'The monitor must use the original device serial' }
    $begin = ([DateTime]$start.startUtc).ToUniversalTime()
    $process = Get-Process -Id $start.pid
} else {
    $process = Start-Process -FilePath $adb -ArgumentList $arguments -WindowStyle Hidden -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    @{startUtc=$begin.ToString('o');pid=$process.Id;seconds=$Seconds;head=(& git -C $root rev-parse HEAD);serial=$Serial;device=(& $adb devices)} | ConvertTo-Json | Set-Content -LiteralPath $manifest -Encoding utf8
}
while (-not $process.HasExited) {
    # pidof has no stdout until instrumentation creates the application process.
    $live = (@(& $adb -s $Serial shell pidof $package) -join '').Trim()
    $info = if ($live) { (& $adb -s $Serial shell dumpsys meminfo $live) -join "`n" } else { 'process absent' }
    $cpu = (& $adb -s $Serial shell dumpsys cpuinfo) | Select-String -SimpleMatch $package
    @{elapsedSeconds=([DateTime]::UtcNow-$begin).TotalSeconds;pid=$live;meminfo=$info;cpu=($cpu -join "`n")} | ConvertTo-Json -Compress | Add-Content -LiteralPath $metrics -Encoding utf8
    & $adb -s $Serial pull $remote $memory *> $null
    Start-Sleep -Seconds 30
    $process.Refresh()
}
$process.WaitForExit()
& $adb -s $Serial pull $remote $memory *> $null
$raw = Get-Content -LiteralPath $stdout -Raw
@{startUtc=$begin.ToString('o');endUtc=[DateTime]::UtcNow.ToString('o');seconds=$Seconds;adbExitCode=$process.ExitCode;instrumentationPassed=($raw -match 'OK \(1 test\)' -and $raw -notmatch 'FAILURES!!!|INSTRUMENTATION_FAILED');head=(& git -C $root rev-parse HEAD)} | ConvertTo-Json | Set-Content -LiteralPath $result -Encoding utf8
