import { useEffect, useRef } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { usePlayerStore } from "../../store/playerStore";
import { getSetting, setSetting } from "../api/client";
import { cleanTrackArtist } from "../api/mappers";
import { hasNativeAndroidQueue, getNativeAndroidSession } from "./nativeAndroidPlayer";
import type { Track, RepeatMode } from "../types";

const KEY_SESSION = "player.session";
const CHECKPOINT = "cryon.player.checkpoint.v2";
type Player = ReturnType<typeof usePlayerStore.getState>;
export interface PersistedSession {
  version?: number;
  queue: Track[];
  currentIndex: number;
  position?: number;
  isPlaying?: boolean;
  radio?: boolean;
  radioSeed?: Track | null;
  repeat?: RepeatMode;
  shuffle?: boolean;
  flowSessionId?: string;
  savedAt?: number;
}
export function snapshotSession(state: Player, now = Date.now()): PersistedSession {
  // Keep the current item even in a long queue, and retain useful back history.
  const first = Math.max(0, state.currentIndex - 50);
  return {
    version: 2, queue: state.queue.slice(first, first + 200), currentIndex: state.currentIndex - first,
    position: Math.max(0, state.progress), isPlaying: state.isPlaying, radio: state.radio,
    radioSeed: state.radioSeed, repeat: state.repeat, shuffle: state.shuffle,
    flowSessionId: state.flowSessionId, savedAt: now,
  };
}
export function restoreSession(raw: string): Partial<Player> {
  const saved = JSON.parse(raw) as PersistedSession;
  if (!Array.isArray(saved.queue) || !saved.queue.length || saved.queue.length > 1000 || saved.queue.some((t) => !t || typeof t.id !== "string" || typeof t.title !== "string")) return {};
  const queue = saved.queue.map((t) => ({ ...t, artist: cleanTrackArtist(t.artist || "", t.source) }));
  const currentIndex = Math.max(0, Math.min(Math.trunc(saved.currentIndex || 0), queue.length - 1));
  const duration = queue[currentIndex].duration;
  const position = Number.isFinite(saved.position) ? Math.max(0, Math.min(Number(saved.position), duration > 0 ? duration : Number.MAX_SAFE_INTEGER)) : 0;
  return { queue, currentIndex, progress: position, seekTarget: position,
    seekNonce: usePlayerStore.getState().seekNonce + 1, isPlaying: false, engineDuration: 0,
    radio: saved.radio === true, radioSeed: saved.radioSeed || null,
    repeat: ["off", "one", "all"].includes(saved.repeat || "") ? saved.repeat : "off",
    shuffle: saved.shuffle === true, flowSessionId: saved.flowSessionId || "" };
}
export function usePlayerPersistence() {
  const hydrated = useRef(false);
  const navigate = useNavigate();
  const location = useLocation();
  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const [vol, muted, route, backend] = await Promise.all([getSetting("player.volume"), getSetting("player.muted"), getSetting("ui.lastRoute"), getSetting(KEY_SESSION)]);
        if (cancelled) return;
        const patch: Partial<Player> = {};
        if (vol !== "" && Number.isFinite(Number(vol))) patch.volume = Math.max(0, Math.min(100, Number(vol)));
        if (muted !== "") patch.muted = muted === "1";
        if (!usePlayerStore.getState().queue.length) {
          try {
            let raw = backend;
            const local = hasNativeAndroidQueue() ? getNativeAndroidSession(localStorage.getItem("cryon.activeProfile") || "guest") : localStorage.getItem(CHECKPOINT);
            if (local && (!backend || (JSON.parse(local).savedAt || 0) > (JSON.parse(backend).savedAt || 0))) raw = local;
            if (raw) Object.assign(patch, restoreSession(raw));
          } catch { /* A damaged session never prevents opening the library. */ }
        }
        usePlayerStore.setState(patch);
        if (route.startsWith("/") && route !== "/" && location.pathname === "/") navigate(route, { replace: true });
      } finally { hydrated.current = true; }
    })().catch(() => {});
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    let dirty = false;
    let lastBackend = 0;
    let writing = Promise.resolve();
    const save = (force = false) => {
      if (!hydrated.current || !dirty) return;
      const state = usePlayerStore.getState();
      // Media3 owns background checkpoints. WebView must not overwrite its state.
      if (!hasNativeAndroidQueue()) {
        const raw = JSON.stringify(snapshotSession(state));
        try { localStorage.setItem(CHECKPOINT, raw); } catch { /* SQLite write still proceeds. */ }
        if (force || Date.now() - lastBackend >= 5000) {
          lastBackend = Date.now(); dirty = false;
          writing = writing.catch(() => {}).then(() => setSetting(KEY_SESSION, raw));
        }
      }
      void setSetting("player.volume", String(state.volume)).catch(() => {});
      void setSetting("player.muted", state.muted ? "1" : "0").catch(() => {});
    };
    const unsubscribe = usePlayerStore.subscribe((s, old) => {
      if (s.queue !== old.queue || s.currentIndex !== old.currentIndex || s.progress !== old.progress || s.isPlaying !== old.isPlaying || s.radio !== old.radio || s.flowSessionId !== old.flowSessionId || s.repeat !== old.repeat || s.shuffle !== old.shuffle || s.volume !== old.volume || s.muted !== old.muted) dirty = true;
      if (s.isPlaying !== old.isPlaying || s.currentIndex !== old.currentIndex || s.queue !== old.queue) save(true);
    });
    const timer = window.setInterval(() => save(), 1000);
    const flush = () => save(true);
    window.addEventListener("pagehide", flush);
    document.addEventListener("visibilitychange", flush);
    return () => { flush(); unsubscribe(); clearInterval(timer); window.removeEventListener("pagehide", flush); document.removeEventListener("visibilitychange", flush); };
  }, []);
  useEffect(() => {
    const t = window.setTimeout(() => { if (hydrated.current) void setSetting("ui.lastRoute", location.pathname).catch(() => {}); }, 500);
    return () => window.clearTimeout(t);
  }, [location.pathname]);
}
