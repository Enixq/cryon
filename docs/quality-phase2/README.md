# Measured quality audit results

The Russian report is [QUALITY_PHASE2.md](../../QUALITY_PHASE2.md). These are
three independent real six-hour runs on 14 December 2026, not one integrated
six-hour application test. Each result has an actual completion sample and a
successful runner result. Earlier failed and interrupted runs remain locally
in `build/quality-phase2`; they are not included as successful runs here.

- `windows.csv`: production playback controller and real mpv, silent decoding
  of real MP3, local file/HTTP Range replacement, volume, pause, seek and HTTP 503.
- `windows-processes.csv`: exact controller host and its current mpv child.
  mpv is replaced repeatedly; a small RSS sample can belong to a newly starting
  decoder. This is not the complete Wails/WebView2 application footprint.
- `android.csv`: main process of the isolated x86 Android test package,
  Media3 playback, Go/SQLite initialized, local fixture resolver/radio/Cloud.
  Foreground WebView runs the production React playback engine in a minimal
  fixture component. Separate WebView renderer processes are not counted.
- `ui.csv`: complete compiled frontend in Chromium with browser fallback data,
  without Wails/Go integration. Both normal and controlled-GC samples are kept;
  compare the same route and stage when assessing heap growth.
- `metrics.json`: completion checks, observed sampling gaps, 1/3/6-hour
  checkpoints, component CPU counters, memory statistics and fixture retention A/B.
- `artifacts.json`: local build hashes and scope. No production release was made.
- `memory.png`: plots from the CSV/JSON input, with scope stated on each panel.

Counters use bytes unless a name explicitly contains `Kb` (Android KiB).
Charts use MiB (1024² bytes), time axes use elapsed hours. Counters overlap:
do not add Java/native/Go counters to PSS. Disk cache sizes are not RAM.
STOP/GC is a diagnostic measurement, not a proposed runtime optimization.

The small remaining UI heap drift and a separate unexplained Cloud Previous
failure are recorded in the report. The successful runs do not prove that
memory leaks, service failures or physical-device problems cannot occur.

To regenerate using the locally retained raw measurements, with Python and
matplotlib installed:

```powershell
python scripts/quality-summarize.py --output docs/quality-phase2
```

The script only reads measurement files and writes numerical reports/plots. It
does not operate the application, networks, accounts, devices or system clocks.
