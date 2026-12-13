import { create } from "zustand";
import * as App from "../../../wailsjs/go/main/App";
import { cloud } from "../../../wailsjs/go/models";
import { currentAccount } from "../api/client";
import { splitTrackId } from "../api/mappers";
import { usePlayerStore } from "../../store/playerStore";
import type { SourceId, Track } from "../types";
import { configureNativeAndroidConnect } from "./nativeAndroidPlayer";
import { apiV1BaseUrl } from "../api/v1";
export function publicCover(value?: string): string {
  try {
    if ((value || "").length > 2048) return "";
    const u = new URL(value || "");
    const h = u.hostname.toLowerCase();
    if (
      u.protocol !== "https:" ||
      u.username ||
      u.password ||
      u.port ||
      ![
        "ytimg.com",
        "youtube.com",
        "yandex.net",
        "scdn.co",
        "sndcdn.com",
        "userapi.com",
        "vkuserphoto.ru",
        "mzstatic.com",
      ].some((d) => h === d || h.endsWith("." + d))
    )
      return "";
    u.search = "";
    u.hash = "";
    return u.href;
  } catch {
    return "";
  }
}

export const useConnectStore = create<{
  devices: cloud.ConnectDevice[];
  presence?: cloud.ConnectPresence;
  enabled: boolean;
  signedIn: boolean;
  error: string;
  selected: string;
  busy: boolean;
  profileId: string;
  devicesReceivedAt: number;
}>(() => ({
  devices: [],
  enabled: true,
  signedIn: false,
  error: "",
  selected: "",
  busy: false,
  profileId: "",
  devicesReceivedAt: 0,
}));

export function connectSnapshot(): cloud.ConnectSnapshot {
  const s = usePlayerStore.getState();
  const current = s.queue[s.currentIndex];
  const available = current?.source === "local" ? [] : s.queue.filter((t) => t.source !== "local");
  const offset = Math.max(0, available.findIndex((t) => t.id === current?.id) - 50);
  const queue = available.slice(offset, offset + 200);
  return cloud.ConnectSnapshot.createFrom({
    queue: queue.map((t) => ({
      service: t.source,
      trackId: splitTrackId(t.id).rawId,
      title: t.title,
      artists: t.artists || [t.artist],
      duration: t.duration,
      coverUrl: publicCover(t.coverUrl),
    })),
    index: Math.max(
      0,
      queue.findIndex((t) => t.id === current?.id),
    ),
    position: Math.min(86400, Math.max(0, s.progress)),
    playing: Boolean(queue.length && s.isPlaying),
    volume: s.muted ? 0 : s.volume,
    shuffle: s.shuffle,
    repeat: s.repeat,
  });
}

function playbackStarted(id: string): { promise: Promise<void>; cancel: () => void } {
  let cancel = () => {};
  const promise = new Promise<void>((resolve, reject) => {
    const onStarted = (event: Event) => {
      if ((event as CustomEvent<string>).detail === id) {
        cancel();
        resolve();
      }
    };
    const timer = setTimeout(() => {
      cancel();
      reject(new Error("timeout"));
    }, 12000);
    cancel = () => {
      clearTimeout(timer);
      window.removeEventListener("cryon:playback-started", onStarted);
    };
    window.addEventListener("cryon:playback-started", onStarted);
  });
  return { promise, cancel };
}

/** Typed local player calls only. Cloud can never name an arbitrary RPC. */
export async function executeConnectCommand(command: cloud.ConnectCommand): Promise<void> {
  const profile = await App.CloudActiveProfile();
  if (profile.guest || profile.id !== command.profileId) throw new Error("stale");
  if (Date.parse(command.expiresAt as string) <= Date.now()) throw new Error("timeout");
  const s = usePlayerStore.getState();
  switch (command.kind) {
    case "play":
      s.play();
      break;
    case "pause":
      s.pause();
      break;
    case "toggle":
      s.togglePlay();
      break;
    case "next":
      s.next();
      break;
    case "previous":
      s.previous();
      break;
    case "seek":
      s.seek(command.arguments.value);
      break;
    case "volume":
      s.setVolume(command.arguments.value);
      break;
    case "shuffle":
      if (s.shuffle !== Boolean(command.arguments.value)) s.toggleShuffle();
      break;
    case "repeat":
      usePlayerStore.setState({
        repeat: ["off", "all", "one"][command.arguments.value] as "off" | "all" | "one",
      });
      break;
    case "state":
      break;
    case "handoff": {
      const snapshot = command.arguments.snapshot;
      if (!snapshot || !snapshot.queue.length) throw new Error("service_unavailable");
      await App.CloudConnectPrepare(command.profileId, snapshot);
      const active = await App.CloudActiveProfile();
      if (active.id !== command.profileId || active.guest) throw new Error("stale");
      const queue: Track[] = snapshot.queue.map((t) => ({
        id: `${t.service}:${t.trackId}`,
        source: t.service as SourceId,
        title: t.title,
        artist: t.artists.join(", "),
        artists: t.artists,
        duration: t.duration,
        coverUrl: publicCover(t.coverUrl) || undefined,
        accent: "violet",
        playableKind: "stream",
      }));
      const target = queue[snapshot.index];
      if (!target) throw new Error("service_unavailable");
      const observed = snapshot.playing ? playbackStarted(target.id) : undefined;
      try {
        s.replaceRemoteState({
          queue,
          currentIndex: snapshot.index,
          progress: snapshot.position,
          volume: snapshot.volume,
          isPlaying: snapshot.playing,
          muted: false,
          shuffle: snapshot.shuffle,
          repeat: snapshot.repeat as "off" | "all" | "one",
          playbackOnThisDevice: true,
          playbackDeviceId: "host",
          seekNonce: s.seekNonce + 1,
        });
        if (observed) await observed.promise;
      } finally {
        observed?.cancel();
      }
      break;
    }
    default:
      throw new Error("execution_failed");
  }
}

export async function sendConnectCommand(
  target: string,
  kind: string,
  value = 0,
  snapshot?: cloud.ConnectSnapshot,
): Promise<void> {
  const state = useConnectStore.getState();
  if (state.busy) throw new Error("Дождитесь завершения предыдущей команды");
  const command = cloud.ConnectCommand.createFrom({
    id: crypto.randomUUID(),
    targetDeviceId: target,
    kind,
    profileId: state.profileId,
    arguments: { value, snapshot },
    ownerRevision: state.presence?.ownerRevision || 0,
  });
  useConnectStore.setState({ busy: true, error: "" });
  try {
    try {
      await App.CloudConnectSend(command);
    } catch {
      await App.CloudConnectSend(command);
    }
    const deadline = Date.now() + 22000;
    while (Date.now() < deadline) {
      const result = await App.CloudConnectResult(command.id);
      if (result.status === "completed") {
        try {
          const devices = await App.CloudConnectDevices();
          if (useConnectStore.getState().profileId === state.profileId)
            useConnectStore.setState({ devices, devicesReceivedAt: Date.now() });
        } catch {
          /* An acknowledged command remains successful if the refresh is offline. */
        }
        return;
      }
      if (["failed", "expired", "target_offline", "device_revoked"].includes(result.status)) {
        throw new Error(
          result.result === "service_unavailable"
            ? "На устройстве недоступен нужный музыкальный сервис или трек"
            : result.status === "target_offline"
              ? "Устройство не в сети"
              : result.status === "device_revoked"
                ? "Доступ устройства отозван"
                : "Устройство не выполнило команду",
        );
      }
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
    throw new Error("Устройство не подтвердило выполнение вовремя");
  } catch (error) {
    const message =
      error instanceof Error && !/HTTP|https?:|Cloud/.test(error.message)
        ? error.message
        : "Не удалось выполнить команду. Проверьте связь и доступ устройства.";
    useConnectStore.setState({ error: message });
    throw new Error(message);
  } finally {
    useConnectStore.setState({ busy: false });
  }
}

export function startCloudConnect(): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout>;
  let lastHeartbeat = 0;
  let failures = 0;
  let wasOwner = false;
  let pendingHandoffUntil = 0;
  let running = false;
  let sessionProfile = "";
  const lease = setInterval(() => {
    // Cloud Connect is an optional control/synchronization channel. A lost
    // heartbeat must not stop the local audio: the player is fully capable of
    // continuing with its already resolved stream and pausing here caused the
    // visible "Connect unavailable" banner to turn into a playback outage.
    // Stop only while an explicit handoff is waiting for the target to claim
    // ownership; that is a deliberate safety boundary, not a network timeout.
    if (pendingHandoffUntil > 0 && Date.now() > pendingHandoffUntil) {
      usePlayerStore.getState().pause();
      pendingHandoffUntil = 0;
    }
  }, 1000);
  const tick = async () => {
    if (stopped || running) return;
    running = true;
    let delay = 1000;
    try {
      if (window.CryonAndroid && document.visibilityState === "hidden") return;
      const account = await currentAccount();
      if (stopped) return;
      if (!account || account.isGuest) {
        configureNativeAndroidConnect({ enabled: false });
        useConnectStore.setState({
          signedIn: false,
          devices: [],
          presence: undefined,
          selected: "",
          profileId: "",
        });
        delay = 5000;
        return;
      }
      const profile = await App.CloudActiveProfile();
      if (sessionProfile && sessionProfile !== profile.id) {
        configureNativeAndroidConnect({ enabled: false });
        usePlayerStore.getState().pause();
        useConnectStore.setState({
          signedIn: false,
          devices: [],
          presence: undefined,
          selected: "",
          profileId: "",
        });
        stopped = true;
        return;
      }
      sessionProfile = profile.id;
      useConnectStore.setState({ profileId: profile.id });
      useConnectStore.setState({ signedIn: true });
      const preferLAN = false;
      if (Date.now() - lastHeartbeat >= 1000) {
        const enabled = (await App.GetSetting("connect.remoteEnabled")) !== "false";
        configureNativeAndroidConnect({
          enabled: !preferLAN,
          remoteEnabled: enabled,
          baseUrl: apiV1BaseUrl(),
          profileId: profile.id,
        });
        const presence = await App.CloudConnectHeartbeatForProfile(
          profile.id,
          connectSnapshot(),
          enabled && !preferLAN,
        );
        if (stopped) return;
        if (
          wasOwner &&
          !pendingHandoffUntil &&
          presence.ownerDeviceId &&
          presence.ownerDeviceId !== presence.deviceId
        )
          usePlayerStore.getState().pause();
        if (presence.ownerDeviceId === presence.deviceId) pendingHandoffUntil = 0;
        wasOwner = presence.ownerDeviceId === presence.deviceId;
        lastHeartbeat = Date.now();
        useConnectStore.setState({ presence, enabled, error: "" });
        if (!preferLAN && localStorage.getItem("cryon.device.cloudConnectActive") !== "1") {
          localStorage.setItem("cryon.device.cloudConnectActive", "1");
          window.dispatchEvent(new Event("cryon:device-connection-changed"));
        }
        const devices = await App.CloudConnectDevices();
        if (!stopped) useConnectStore.setState({ devices: devices, devicesReceivedAt: Date.now() });
      }
      if (
        !preferLAN &&
        useConnectStore.getState().enabled &&
        !(window.CryonAndroid && document.visibilityState === "hidden")
      ) {
        const commands = await App.CloudConnectPollForProfile(profile.id);
        for (const command of commands) {
          if (stopped) break;
          try {
            await executeConnectCommand(command);
          } catch (error) {
            if (command.kind === "handoff") usePlayerStore.getState().pause();
            const result =
              error instanceof Error && ["stale", "timeout"].includes(error.message)
                ? error.message
                : command.kind === "handoff"
                  ? "service_unavailable"
                  : "execution_failed";
            await App.CloudConnectAck(command.id, "failed", result).catch(() => {});
            continue;
          }
          // Persist completion before sending it. A lost ACK is replayed from
          // the receipt on the next poll; it must never turn success into failure
          // or execute toggle/next a second time.
          if (command.kind === "handoff") pendingHandoffUntil = Date.now() + 20000;
          await App.CloudConnectAck(command.id, "completed", "ok").catch(() => {});
        }
      }
      failures = 0;
    } catch {
      failures++;
      delay = Math.min(60000, 1000 * 2 ** Math.min(failures, 6)) + Math.random() * 500;
      useConnectStore.setState({
        error: "Cryon Connect недоступен. Проверьте сеть и версию Cloud-сервера.",
        devices: [],
      });
    } finally {
      running = false;
      if (!stopped) timer = setTimeout(() => void tick(), delay);
    }
  };
  const wake = () => {
    lastHeartbeat = 0;
    clearTimeout(timer);
    void tick();
  };
  window.addEventListener("online", wake);
  window.addEventListener("cryon:foreground", wake);
  window.addEventListener("focus", wake);
  void tick();
  return () => {
    stopped = true;
    clearTimeout(timer);
    clearInterval(lease);
    window.removeEventListener("online", wake);
    window.removeEventListener("cryon:foreground", wake);
    window.removeEventListener("focus", wake);
    useConnectStore.setState({
      devices: [],
      presence: undefined,
      selected: "",
      profileId: "",
      signedIn: false,
    });
  };
}

// One bounded command queue. Slider drags replace the pending value, so the
// final volume/seek is delivered even if an earlier command is still pending.
type QueuedControl = {
  target: string;
  kind: string;
  value: number;
  profile: string;
  selected: string;
};
const controls: QueuedControl[] = [];
let draining = false;
export function queueConnectControl(target: string, kind: string, value = 0) {
  const s = useConnectStore.getState();
  if (kind === "volume" || kind === "seek") {
    const index = controls.findIndex((c) => c.target === target && c.kind === kind);
    if (index >= 0) controls.splice(index, 1);
  }
  if (controls.length >= 32) {
    useConnectStore.setState({ error: "Дождитесь выполнения команд" });
    return;
  }
  controls.push({ target, kind, value, profile: s.profileId, selected: s.selected });
  if (draining) return;
  draining = true;
  void (async () => {
    try {
      while (controls.length) {
        await new Promise((resolve) => setTimeout(resolve, 100));
        const c = controls.shift()!;
        const deadline = Date.now() + 22000;
        while (useConnectStore.getState().busy && Date.now() < deadline)
          await new Promise((resolve) => setTimeout(resolve, 100));
        const current = useConnectStore.getState();
        if (current.profileId !== c.profile || current.selected !== c.selected || !current.signedIn)
          continue;
        await sendConnectCommand(c.target, c.kind, c.value).catch(() => {});
      }
    } finally {
      draining = false;
    }
  })();
}
