"""Summarize measured audit runs; incomplete or interrupted runs remain incomplete.

Raw input stays in build/quality-phase2 and frontend/output/playwright. Output
contains counters only, without stream URLs, credentials or device file paths.
Requires matplotlib; no application or operating-system state is changed.
"""

import argparse
import csv
import json
import statistics
from pathlib import Path


def read_jsonl(path):
    if not path.exists():
        return []
    rows = []
    lines = path.read_text(encoding="utf-8-sig").splitlines()
    for index, line in enumerate(lines):
        try:
            rows.append(json.loads(line))
        except json.JSONDecodeError:
            if index != len(lines) - 1:
                raise
    return rows


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8-sig")) if path.exists() else {}


def numbers(rows, key):
    return [r[key] for r in rows if isinstance(r.get(key), (int, float))]


def describe(values):
    if not values:
        return None
    return dict(first=values[0], last=values[-1], minimum=min(values),
                median=statistics.median(values), maximum=max(values))


def checkpoints(rows):
    return {
        str(hour): next((r for r in rows if r.get("elapsedSeconds", 0) >= hour * 3600), None)
        for hour in (1, 3, 6)
    }


def save_csv(path, rows):
    if not rows:
        return
    fields = list(dict.fromkeys(k for r in rows for k in r))
    with path.open("w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fields)
        writer.writeheader()
        writer.writerows(rows)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--windows", default="windows-postrestart")
    parser.add_argument("--android", default="android-latest")
    parser.add_argument("--ui", default="postrestart")
    parser.add_argument("--seconds", type=int, default=21600)
    parser.add_argument("--output", default="build/quality-phase2/summary")
    args = parser.parse_args()
    root = Path(__file__).resolve().parent.parent
    raw = root / "build/quality-phase2"
    output = root / args.output
    output.mkdir(parents=True, exist_ok=True)
    seconds = args.seconds
    windows_raw = read_jsonl(raw / f"{args.windows}-{seconds}-memory.jsonl")
    windows = [{k: r[k] for k in ("stage", "elapsedSeconds", "cycles", "heapAllocBytes", "goroutines", "numGC", "pauseTotalNs", "requests") if k in r} for r in windows_raw]
    processes = read_jsonl(raw / f"{args.windows}-{seconds}-processes.jsonl")
    rss = []
    for r in processes:
        p = r.get("processes", [])
        host = next((v for v in p if "soak.test" in v.get("name", "")), {})
        mpv = next((v for v in p if v.get("name") == "mpv"), {})
        rss.append(dict(elapsedSeconds=r["elapsedSeconds"], hostRSSBytes=host.get("rssBytes"),
                        mpvRSSBytes=mpv.get("rssBytes"), hostPrivateBytes=host.get("privateBytes"),
                        hostCPUSeconds=host.get("cpuSeconds"), hostThreads=host.get("threads"),
                        hostHandles=host.get("handles")))
    android_raw = read_jsonl(raw / f"{args.android}-{seconds}-memory.jsonl")
    android = []
    for r in android_raw:
        item = {k: r[k] for k in ("stage", "elapsedSeconds", "pssKb", "javaUsedBytes", "nativeAllocatedBytes", "threads", "processCpuMs", "historyRequests", "resolveRequests", "retainedFixtureRequests", "queueSize", "cacheBytes", "media3CacheBytes", "goStreamCacheBytes", "webViewProfileBytes") if k in r}
        for key in ("heapAllocBytes", "goroutines", "numGC", "pauseTotalNs"):
            if key in r.get("go", {}):
                item["go" + key[0].upper() + key[1:]] = r["go"][key]
        android.append(item)
    ui_raw = read_jsonl(root / f"frontend/output/playwright/quality-phase2-memory-{seconds}-{args.ui}.jsonl")
    ui = [dict(stage=r["stage"], elapsedSeconds=r["elapsedSeconds"], cycles=r["cycles"],
               route=r["route"], pageErrors=r["pageErrors"], jsHeapBytes=r["heap"]["usedSize"],
               documents=r["dom"]["documents"], nodes=r["dom"]["nodes"],
               listeners=r["dom"]["jsEventListeners"]) for r in ui_raw]
    for row, raw_row in zip(ui, ui_raw):
        metrics = {v["name"]: v["value"] for v in raw_row.get("performance", [])}
        for metric in ("ScriptDuration", "TaskDuration", "ProcessTime"):
            if metric in metrics:
                row[metric] = metrics[metric]
    retained = read_jsonl(raw / "android-retained-300-memory.jsonl")
    bounded = read_jsonl(raw / "android-bounded-300-memory.jsonl")
    sources = dict(windows=windows, android=android, ui=ui)
    result_files = dict(windows=raw / f"{args.windows}-{seconds}-result.json",
                        android=raw / f"{args.android}-{seconds}-result.json",
                        ui=raw / f"ui-{args.ui}-{seconds}-result.json")
    summary = dict(requestedSeconds=seconds, units="Bytes unless explicitly named Kb; charts use MiB",
                   scope=dict(windows="Production controller and mpv, not full Wails UI",
                              android="Emulator Media3, Go/SQLite active; fixture resolver/radio/Cloud",
                              ui="Production frontend with browser fallback data, without native backend"))
    for name, rows in sources.items():
        active = [r for r in rows if r["stage"] in ("playing", "foreground", "completed", "navigating", "after-gc", "completed-after-gc")]
        completed = next((r for r in rows if r["stage"] in ("completed", "completed-after-gc")), None)
        result = read_json(result_files[name])
        reported_pass = result.get("instrumentationPassed") if name == "android" else result.get("exitCode") == 0
        summary[name] = dict(completed=bool(completed and completed["elapsedSeconds"] >= seconds and reported_pass),
                             maxObservedActiveSeconds=max(numbers(active, "elapsedSeconds"), default=0),
                             completionSample=completed, result=result,
                             checkpoints=checkpoints([r for r in active if name != "ui" or "gc" in r["stage"]]),
                             measured={k: describe(numbers(rows, k)) for k in ("pssKb", "javaUsedBytes", "nativeAllocatedBytes", "goHeapAllocBytes", "goGoroutines", "heapAllocBytes", "goroutines", "jsHeapBytes", "threads", "queueSize", "media3CacheBytes") if numbers(rows, k)},
                             maxSamplingGapSeconds=max((b["elapsedSeconds"] - a["elapsedSeconds"] for a, b in zip(active, active[1:])), default=0))
        save_csv(output / f"{name}.csv", rows)
    summary["windowsProcesses"] = {k: describe(numbers(rss, k)) for k in ("hostRSSBytes", "mpvRSSBytes", "hostPrivateBytes", "hostThreads", "hostHandles")}
    def cpu_percent(rows, counter, units_per_second):
        pairs = [(a, b) for a, b in zip(rows, rows[1:]) if isinstance(a.get(counter), (int, float)) and isinstance(b.get(counter), (int, float)) and b["elapsedSeconds"] > a["elapsedSeconds"] and b[counter] >= a[counter]]
        duration = sum(b["elapsedSeconds"] - a["elapsedSeconds"] for a, b in pairs)
        cpu = sum(b[counter] - a[counter] for a, b in pairs) / units_per_second
        return dict(cpuSeconds=cpu, observedSeconds=duration, percentOfOneCore=cpu / duration * 100) if duration else None
    summary["componentCPU"] = dict(windowsHost=cpu_percent(rss, "hostCPUSeconds", 1),
                                    androidProcessIncludingFixture=cpu_percent(android, "processCpuMs", 1000),
                                    chromiumRenderer=cpu_percent(ui, "ProcessTime", 1))
    summary["uiAfterGCByRoute"] = {route: describe(numbers([r for r in ui if "gc" in r["stage"] and r["route"] == route], "jsHeapBytes")) for route in sorted({r["route"] for r in ui})}
    summary["fixtureRetention"] = dict(retained=retained, bounded=bounded)
    save_csv(output / "windows-processes.csv", rss)
    (output / "metrics.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")

    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt
    plt.rcParams.update({"font.size": 9, "axes.spines.top": False, "axes.spines.right": False})
    fig, axes = plt.subplots(3, 2, figsize=(13, 11), constrained_layout=True)
    mib = 1024 ** 2

    def line(ax, rows, key, label, scale=1):
        selected = [r for r in rows if isinstance(r.get(key), (int, float))]
        if selected:
            ax.plot([r["elapsedSeconds"] / 3600 for r in selected], [r[key] / scale for r in selected], label=label, linewidth=1)

    line(axes[0, 0], android, "pssKb", "Total PSS", 1024)
    line(axes[0, 0], android, "javaUsedBytes", "Java used", mib)
    line(axes[0, 0], android, "nativeAllocatedBytes", "Native allocated", mib)
    line(axes[0, 0], android, "goHeapAllocBytes", "Go heap", mib)
    axes[0, 0].set(title="Android memory (overlapping counters)", ylabel="MiB")
    for key, label in (("media3CacheBytes", "Media3 cache"), ("goStreamCacheBytes", "Go stream cache"), ("webViewProfileBytes", "WebView profile")):
        line(axes[0, 1], android, key, label, mib)
    axes[0, 1].axhline(256, color="#999999", linestyle="--", linewidth=1, label="Media3 configured limit")
    axes[0, 1].set(title="Android disk use (not RAM)", ylabel="MiB")
    line(axes[1, 0], rss, "hostRSSBytes", "Go controller host RSS", mib)
    line(axes[1, 0], rss, "mpvRSSBytes", "Current mpv RSS", mib)
    axes[1, 0].set(title="Windows component processes", ylabel="MiB")
    line(axes[1, 1], windows, "heapAllocBytes", "Go controller heap", mib)
    axes[1, 1].set(title="Windows Go heap", ylabel="MiB")
    for route in sorted({r["route"] for r in ui}):
        line(axes[2, 0], [r for r in ui if "gc" in r["stage"] and r["route"] == route], "jsHeapBytes", route, mib)
    axes[2, 0].set(title="Chromium frontend heap after controlled GC", ylabel="MiB")
    labels, before, after = [], [], []
    for name, rows in (("Retained requests", retained), ("No retained requests", bounded)):
        a = next((r for r in rows if r["stage"] == "released-retaining-fixture-after-gc"), None)
        b = next((r for r in rows if r["stage"] == "released-cleared-fixture-after-gc"), None)
        if a and b:
            labels.append(name); before.append(a["javaUsedBytes"] / mib); after.append(b["javaUsedBytes"] / mib)
    x = list(range(len(labels)))
    axes[2, 1].bar([i - .18 for i in x], before, width=.36, label="STOP + GC")
    axes[2, 1].bar([i + .18 for i in x], after, width=.36, label="Clear fixture lists + GC")
    axes[2, 1].set(xticks=x, xticklabels=labels, title="Separate 300-second fixture A/B", ylabel="Java used, MiB")
    for index, ax in enumerate(axes.flat):
        ax.grid(axis="y", alpha=.2)
        if index != 5:
            ax.set_xlabel("Elapsed hours")
        handles, _ = ax.get_legend_handles_labels()
        if handles:
            ax.legend(fontsize=7, loc="best")
    states = ", ".join(f"{name}: {'completed' if summary[name]['completed'] else 'incomplete'}" for name in sources)
    fig.suptitle("Cryon quality audit — measured components\n" + states, fontsize=13)
    fig.savefig(output / "memory.png", dpi=150)
    plt.close(fig)
    print(json.dumps({name: {k: summary[name][k] for k in ("completed", "maxObservedActiveSeconds", "maxSamplingGapSeconds")} for name in sources}, indent=2))


if __name__ == "__main__":
    main()
