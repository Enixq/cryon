import { usePlaybackView } from "../lib/playbackView";
import { useConnectStore } from "../lib/cloudConnect";
export function PlaybackStatus() {
  const { remote, deviceName, unavailable } = usePlaybackView();
  const { error, busy } = useConnectStore();
  if (!remote && !error) return null;
  return (
    <div className="flex shrink-0 items-center justify-between gap-3 border-t border-white/5 bg-[#111320] px-4 py-1.5 text-xs">
      <p role={error ? "alert" : "status"} className={error ? "text-rose-300" : "text-fuchsia-300"}>
        {error ||
          `${deviceName}${unavailable ? " · нет связи" : " · управление в основном плеере"}${busy ? " · выполняется команда…" : ""}`}
      </p>
      <button
        className="shrink-0 text-slate-400"
        onClick={() => useConnectStore.setState(error ? { error: "" } : { selected: "local" })}
      >
        {error ? "Закрыть" : "Локальный плеер"}
      </button>
    </div>
  );
}
