import { useEffect, useRef, useState } from "react";
import { MonitorSpeaker, X, Check } from "lucide-react";
import * as App from "../../../wailsjs/go/main/App";
import { useConnectStore, sendConnectCommand, connectSnapshot } from "../lib/cloudConnect";
import { usePlayerStore } from "../../store/playerStore";

/** Device selection only; playback controls live in the main player. */
export function ConnectDevices() {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const s = useConnectStore();
  useEffect(() => {
    if (!open) return;
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener("keydown", close);
    window.addEventListener("pointerdown", outside);
    return () => {
      window.removeEventListener("keydown", close);
      window.removeEventListener("pointerdown", outside);
    };
  }, [open]);
  return (
    <div ref={root}>
      <button
        type="button"
        aria-label="Устройства Cryon Connect"
        title="Устройства Cryon Connect"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="grid h-9 w-9 place-items-center rounded-lg text-slate-400 hover:bg-white/10 hover:text-fuchsia-300"
      >
        <MonitorSpeaker size={20} />
      </button>
      {open && (
        <section
          aria-label="Выбор устройства воспроизведения"
          className="fixed bottom-28 left-3 z-[200] max-h-[70vh] w-[min(360px,calc(100vw-24px))] space-y-3 overflow-y-auto rounded-2xl border border-white/10 bg-[#111320] p-4 text-white shadow-2xl"
        >
          <div className="flex items-center justify-between">
            <h2 className="font-semibold">Устройство воспроизведения</h2>
            <button aria-label="Закрыть устройства" onClick={() => setOpen(false)}>
              <X size={18} />
            </button>
          </div>
          {!s.signedIn ? (
            <p className="text-sm text-slate-400">Войдите в аккаунт для подключения устройств.</p>
          ) : (
            <>
              <p className="text-xs text-slate-400">
                Выберите устройство — управление появится в основном плеере.
              </p>
              <button
                className="w-full rounded-xl bg-white/5 p-3 text-left text-sm"
                onClick={() => {
                  useConnectStore.setState({ selected: "local", error: "" });
                  setOpen(false);
                }}
              >
                На этом устройстве
              </button>
              <label className="flex gap-2 text-xs text-slate-400">
                <input
                  type="checkbox"
                  checked={s.enabled}
                  onChange={(e) => {
                    const enabled = e.target.checked;
                    void App.SetSetting("connect.remoteEnabled", String(enabled))
                      .then(() => useConnectStore.setState({ enabled }))
                      .catch(() =>
                        useConnectStore.setState({ error: "Не удалось сохранить разрешение" }),
                      );
                  }}
                />
                Разрешить управление этим устройством
              </label>
              {s.devices
                .filter((d) => d.id !== s.presence?.deviceId)
                .map((d) => (
                  <div key={d.id} className="rounded-xl border border-white/10 p-3">
                    <button
                      disabled={!d.online || !d.remoteEnabled}
                      className="flex w-full items-center justify-between text-left text-sm disabled:opacity-50"
                      onClick={() => {
                        usePlayerStore.getState().pause();
                        useConnectStore.setState({ selected: d.id, error: "" });
                        setOpen(false);
                      }}
                    >
                      <span>
                        {d.name || d.platform}
                        <small className="block text-slate-400">
                          {!d.online
                            ? "Не в сети"
                            : !d.remoteEnabled
                              ? "Управление выключено"
                              : "Управлять в основном плеере"}
                        </small>
                      </span>
                      {s.selected === d.id && <Check size={16} />}
                    </button>
                    {d.online && d.remoteEnabled && (
                      <button
                        className="mt-2 text-xs text-fuchsia-300"
                        disabled={s.busy || !d.capabilities.includes("handoff")}
                        onClick={() => {
                          const snapshot =
                            s.devices.find((item) => item.id === s.presence?.ownerDeviceId)
                              ?.snapshot || connectSnapshot();
                          void sendConnectCommand(d.id, "handoff", 0, snapshot)
                            .then(() => {
                              useConnectStore.setState({ selected: d.id });
                              setOpen(false);
                            })
                            .catch(() => {});
                        }}
                      >
                        Перенести музыку на это устройство
                      </button>
                    )}
                  </div>
                ))}
              {!s.devices.some((d) => d.id !== s.presence?.deviceId) && (
                <p className="text-sm text-slate-400">
                  Откройте Cryon под этим аккаунтом на другом устройстве.
                </p>
              )}
              {s.selected && s.selected !== "local" && (
                <button
                  className="text-xs text-fuchsia-300"
                  disabled={s.busy}
                  onClick={() => {
                    const device = s.devices.find((d) => d.id === s.selected);
                    if (device?.snapshot && s.presence?.deviceId)
                      void sendConnectCommand(s.presence.deviceId, "handoff", 0, device.snapshot)
                        .then(() => {
                          useConnectStore.setState({ selected: "local" });
                          setOpen(false);
                        })
                        .catch(() => {});
                  }}
                >
                  Продолжить музыку на этом устройстве
                </button>
              )}
            </>
          )}
          {s.error && (
            <p role="alert" className="text-sm text-rose-300">
              {s.error}
            </p>
          )}
        </section>
      )}
    </div>
  );
}
