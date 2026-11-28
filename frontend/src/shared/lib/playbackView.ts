import { useSyncExternalStore } from "react";
import { usePlayerStore } from "../../store/playerStore";
import { useConnectStore, sendConnectCommand, queueConnectControl } from "./cloudConnect";
import { cloud } from "../../../wailsjs/go/models";
import type { SourceId, Track } from "../types";

type Local = ReturnType<typeof usePlayerStore.getState>;
type View = Local & { remote: boolean; deviceName: string; unavailable: boolean };
const listeners = new Set<() => void>();
let clock = Date.now();
let timer: ReturnType<typeof setInterval> | undefined;
function subscribeClock(callback: () => void) {
  listeners.add(callback);
  if (!timer)
    timer = setInterval(() => {
      clock = Date.now();
      listeners.forEach((fn) => fn());
    }, 250);
  return () => {
    listeners.delete(callback);
    if (!listeners.size) {
      clearInterval(timer);
      timer = undefined;
    }
  };
}
export function remoteTrack(track: cloud.ConnectTrack): Track {
  return {
    id: `${track.service}:${track.trackId}`,
    source: track.service as SourceId,
    title: track.title,
    artists: track.artists,
    artist: track.artists.join(", "),
    duration: track.duration,
    coverUrl: track.coverUrl || undefined,
    accent: "violet",
    playableKind: "stream",
  };
}
export function playbackView(now = Date.now()): View {
  const local = usePlayerStore.getState(),
    connect = useConnectStore.getState();
  const target =
    connect.selected === "local"
      ? undefined
      : connect.selected || (!local.isPlaying ? connect.presence?.ownerDeviceId : undefined);
  const device =
    connect.devices.find((d) => d.id === target && d.id !== connect.presence?.deviceId) ||
    (target && target !== connect.presence?.deviceId
      ? cloud.ConnectDevice.createFrom({
          id: target,
          name: "Устройство недоступно",
          platform: "",
          online: false,
          remoteEnabled: false,
          capabilities: [],
        })
      : undefined);
  if (!connect.signedIn || !device)
    return { ...local, remote: false, deviceName: "Это устройство", unavailable: false };
  const snapshot = device.snapshot;
  const queue = snapshot?.queue.map(remoteTrack) || [];
  const track = queue[snapshot?.index || 0];
  const available = device.online && device.remoteEnabled && !!snapshot;
  // Freeze historical state when stale; never keep advancing an offline player.
  const fresh = device.online && now - connect.devicesReceivedAt < 6000;
  const elapsed =
    fresh && snapshot?.playing ? Math.max(0, now - connect.devicesReceivedAt) / 1000 : 0;
  const progress = Math.min(track?.duration || 86400, (snapshot?.position || 0) + elapsed);
  const command = (kind: string, value = 0) => {
    if (!available || !fresh || !device.capabilities.includes(kind)) {
      useConnectStore.setState({ error: "Устройство недоступно или не поддерживает это действие" });
      return;
    }
    queueConnectControl(device.id, kind, value);
  };
  const unsupported = () =>
    useConnectStore.setState({
      error: "Это действие пока доступно только на устройстве воспроизведения",
    });
  return {
    ...local,
    remote: true,
    deviceName: device.name || device.platform,
    unavailable: !available || !fresh,
    queue,
    currentIndex: snapshot?.index || 0,
    progress,
    engineDuration: track?.duration || 0,
    isPlaying: Boolean(fresh && snapshot?.playing),
    volume: snapshot?.volume || 0,
    muted: snapshot?.volume === 0,
    shuffle: snapshot?.shuffle || false,
    repeat: (snapshot?.repeat || "off") as Local["repeat"],
    radio: false,
    togglePlay: () => command(snapshot?.playing ? "pause" : "play"),
    play: () => command("play"),
    pause: () => command("pause"),
    next: () => command("next"),
    previous: () => command("previous"),
    seek: (n) => command("seek", n),
    setVolume: (n) => command("volume", n),
    toggleMute: () => command("volume", snapshot?.volume ? 0 : 68),
    toggleShuffle: () => command("shuffle", snapshot?.shuffle ? 0 : 1),
    cycleRepeat: () =>
      command("repeat", (["off", "all", "one"].indexOf(snapshot?.repeat || "off") + 1) % 3),
    playAt: (index) => {
      if (available && fresh && snapshot && queue[index])
        void sendConnectCommand(
          device.id,
          "handoff",
          0,
          cloud.ConnectSnapshot.createFrom({ ...snapshot, index, position: 0, playing: true }),
        ).catch(() => {});
    },
    clearQueue: unsupported,
    removeFromQueue: unsupported,
    toggleRadio: unsupported,
    currentTrack: () => track,
    nudgeVolume: (n) => command("volume", Math.max(0, Math.min(100, (snapshot?.volume || 0) + n))),
    effectiveDuration: () => track?.duration || 0,
  };
}
function useView<T = View>(selector?: (state: View) => T): T {
  usePlayerStore();
  useConnectStore();
  useSyncExternalStore(subscribeClock, () => clock);
  const state = playbackView();
  return selector ? selector(state) : (state as unknown as T);
}
export const usePlaybackView = Object.assign(useView, {
  getState: playbackView,
  subscribe: (listener: () => void) => {
    const a = usePlayerStore.subscribe(listener),
      b = useConnectStore.subscribe(listener);
    return () => {
      a();
      b();
    };
  },
});
