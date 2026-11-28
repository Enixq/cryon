import { useEffect, useRef, useState } from "react";
import { MonitorSpeaker, X, Pause, Play, SkipBack, SkipForward } from "lucide-react";
import * as App from "../../../wailsjs/go/main/App";
import { cloud } from "../../../wailsjs/go/models";
import { connectSnapshot, sendConnectCommand, useConnectStore } from "../lib/cloudConnect";

export function ConnectDevices() {
  const [open, setOpen] = useState(false);
  const panel = useRef<HTMLElement>(null);
  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement as HTMLElement | null;
    panel.current?.focus();
    const keys = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
      if (event.key === "Tab") {
        const elements = panel.current?.querySelectorAll<HTMLElement>(
          "button:not(:disabled),input:not(:disabled)",
        );
        if (!elements?.length) return;
        const first = elements[0],
          last = elements[elements.length - 1];
        if (
          event.shiftKey &&
          (document.activeElement === first || document.activeElement === panel.current)
        ) {
          event.preventDefault();
          last.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first.focus();
        }
      }
    };
    window.addEventListener("keydown", keys);
    return () => {
      window.removeEventListener("keydown", keys);
      previous?.focus();
    };
  }, [open]);
  const s = useConnectStore();
  const selected = s.devices.find((d) => d.id === s.selected);
  const current = selected?.snapshot?.queue[selected.snapshot.index];
  const act = (target: string, kind: string, value = 0, snapshot?: cloud.ConnectSnapshot) =>
    void sendConnectCommand(target, kind, value, snapshot).catch(() => {});
  const button =
    "rounded-xl border border-white/10 px-3 py-2 text-sm hover:bg-white/10 disabled:opacity-40";
  return (
    <>
      <button
        aria-label="Устройства Cryon Connect"
        title="Устройства Cryon Connect"
        onClick={() => setOpen(true)}
        className="text-slate-400 hover:text-fuchsia-300"
      >
        <MonitorSpeaker size={20} />
      </button>
      {open && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Cryon Connect"
          className="fixed inset-0 z-[200] flex items-center justify-center bg-black/70 p-4"
          onClick={() => setOpen(false)}
        >
          <section
            ref={panel}
            tabIndex={-1}
            className="max-h-[85vh] w-full max-w-lg space-y-4 overflow-y-auto rounded-3xl border border-white/10 bg-[#111320] p-5 text-white shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h2 className="text-lg font-semibold">Cryon Connect</h2>
              <button aria-label="Закрыть устройства" onClick={() => setOpen(false)}>
                <X size={20} />
              </button>
            </div>
            <p className="text-sm text-slate-400">
              Управляйте плеерами своего аккаунта или перенесите музыку на другое устройство.
            </p>
            {!s.signedIn ? (
              <p>Войдите в аккаунт для подключения устройств.</p>
            ) : (
              <>
                <label className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={s.enabled}
                    onChange={(e) => {
                      const enabled = e.target.checked;
                      void App.SetSetting("connect.remoteEnabled", String(enabled))
                        .then(() => useConnectStore.setState({ enabled }))
                        .catch(() =>
                          useConnectStore.setState({
                            error: "Не удалось сохранить разрешение управления",
                          }),
                        );
                    }}
                  />
                  Разрешить управление этим устройством
                </label>
                {!s.devices.length && (
                  <p className="text-sm text-slate-400">
                    Других активных плееров пока нет. Откройте Cryon под этим аккаунтом на другом
                    устройстве.
                  </p>
                )}
                <div className="space-y-2">
                  {s.devices.map((d) => (
                    <div key={d.id} className="space-y-2 rounded-2xl border border-white/10 p-3">
                      <div className="flex items-center justify-between gap-3">
                        <span>
                          {d.name || d.platform}
                          {d.id === s.presence?.deviceId ? " · это устройство" : ""}
                          <small className="ml-2 text-slate-400">
                            {d.online ? "В сети" : "Не в сети"}
                          </small>
                        </span>
                        {d.id === s.presence?.ownerDeviceId && (
                          <span className="text-xs text-fuchsia-300">
                            Устройство воспроизведения
                          </span>
                        )}
                      </div>
                      {d.online && d.snapshot?.queue[d.snapshot.index] && (
                        <p className="truncate text-sm text-slate-400">
                          {d.snapshot.playing ? "Играет" : "Пауза"}:{" "}
                          {d.snapshot.queue[d.snapshot.index].title}
                        </p>
                      )}
                      {d.id !== s.presence?.deviceId && (
                        <div className="flex flex-wrap gap-2">
                          <button
                            className={button}
                            disabled={!d.online || !d.remoteEnabled || s.busy}
                            onClick={() => useConnectStore.setState({ selected: d.id })}
                          >
                            Управлять
                          </button>
                          <button
                            className={button}
                            disabled={
                              !d.online ||
                              !d.remoteEnabled ||
                              !d.capabilities.includes("handoff") ||
                              s.busy
                            }
                            onClick={() => {
                              const snapshot =
                                s.devices.find((device) => device.id === s.presence?.ownerDeviceId)
                                  ?.snapshot || connectSnapshot();
                              act(d.id, "handoff", 0, snapshot);
                            }}
                          >
                            Перенести сюда
                          </button>
                          {s.presence?.deviceId && d.snapshot?.queue.length ? (
                            <button
                              className={button}
                              disabled={!d.online || s.busy}
                              onClick={() => act(s.presence!.deviceId, "handoff", 0, d.snapshot!)}
                            >
                              Забрать на это устройство
                            </button>
                          ) : null}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
                {selected && selected.id !== s.presence?.deviceId && (
                  <div key={selected.id} className="space-y-3 rounded-2xl bg-white/5 p-4">
                    <p className="text-sm text-fuchsia-300">Управление: {selected.name}</p>
                    <p>{current?.title || "Очередь пуста"}</p>
                    <p className="text-xs text-slate-400">
                      {Math.round(selected.snapshot?.position || 0)} сек. ·{" "}
                      {selected.snapshot?.queue.length || 0} треков
                    </p>
                    <div className="flex items-center gap-4">
                      {[
                        ["previous", SkipBack],
                        ["toggle", selected.snapshot?.playing ? Pause : Play],
                        ["next", SkipForward],
                      ].map(([kind, Icon]) => {
                        const Glyph = Icon as typeof Play;
                        return (
                          <button
                            key={String(kind)}
                            aria-label={String(kind)}
                            disabled={
                              !selected.online ||
                              !selected.remoteEnabled ||
                              !selected.capabilities.includes(String(kind)) ||
                              s.busy
                            }
                            onClick={() => act(selected.id, String(kind))}
                          >
                            <Glyph size={22} />
                          </button>
                        );
                      })}
                    </div>
                    <label className="block text-sm">
                      Позиция
                      <input
                        aria-label="Позиция на удалённом устройстве"
                        type="range"
                        min="0"
                        max={current?.duration || 1}
                        defaultValue={selected.snapshot?.position || 0}
                        disabled={
                          !selected.online ||
                          !selected.remoteEnabled ||
                          !selected.capabilities.includes("seek") ||
                          s.busy
                        }
                        onPointerUp={(e) => act(selected.id, "seek", Number(e.currentTarget.value))}
                        onKeyUp={(e) => {
                          if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key))
                            act(selected.id, "seek", Number(e.currentTarget.value));
                        }}
                        className="w-full"
                      />
                    </label>
                    <label className="block text-sm">
                      Громкость
                      <input
                        aria-label="Громкость удалённого устройства"
                        type="range"
                        min="0"
                        max="100"
                        defaultValue={selected.snapshot?.volume || 0}
                        disabled={
                          !selected.online ||
                          !selected.remoteEnabled ||
                          !selected.capabilities.includes("volume") ||
                          s.busy
                        }
                        onPointerUp={(e) =>
                          act(selected.id, "volume", Number(e.currentTarget.value))
                        }
                        onKeyUp={(e) => {
                          if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key))
                            act(selected.id, "volume", Number(e.currentTarget.value));
                        }}
                        className="w-full"
                      />
                    </label>
                    <ol
                      className="max-h-40 space-y-1 overflow-y-auto text-sm text-slate-400"
                      aria-label="Очередь удалённого устройства"
                    >
                      {selected.snapshot?.queue.map((track, index) => (
                        <li
                          key={`${track.service}:${track.trackId}:${index}`}
                          className={index === selected.snapshot?.index ? "text-fuchsia-300" : ""}
                        >
                          {index + 1}. {track.title} · {track.artists.join(", ")}
                        </li>
                      ))}
                    </ol>
                  </div>
                )}
              </>
            )}
            {s.busy && (
              <p role="status" className="text-sm">
                Ожидание подтверждения устройства…
              </p>
            )}
            {s.error && (
              <p role="alert" className="text-sm text-rose-300">
                {s.error}
              </p>
            )}
          </section>
        </div>
      )}
    </>
  );
}
