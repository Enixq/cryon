import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { Track } from "../shared/types";
import { useAudioEngine } from "./audioEngine";
import { usePlayerStore } from "./playerStore";
import * as api from "../shared/api/client";
import { usePlaybackSettingsStore } from "./playbackSettingsStore";

vi.mock("../shared/api/client", async (original) => ({
  ...await original<typeof import("../shared/api/client")>(),
  playerBackendAvailable: vi.fn(), playerPlay: vi.fn(), playerStop: vi.fn(),
  playerPause: vi.fn(), playerResume: vi.fn(), playerSetVolume: vi.fn(),
  playerSetEqualizer: vi.fn(), playerSetNormalize: vi.fn(), playerStatus: vi.fn(),
  resolvePlayableTrack: vi.fn(), getAudioStreamInfo: vi.fn(),
  getPlaybackUrlForHtml5: vi.fn(), addHistory: vi.fn(),
}));

const song = (id: string): Track => ({ id, source: id.split(":")[0] as Track["source"], title: id, artist: "Artist", duration: 180, accent: "violet" });
const first = song("soundcloud:first"), second = song("soundcloud:second"), third = song("soundcloud:third");
function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(api.playerBackendAvailable).mockResolvedValue(true);
  for (const fn of [api.playerPlay, api.playerStop, api.playerPause, api.playerResume, api.playerSetVolume, api.playerSetEqualizer, api.playerSetNormalize, api.addHistory]) vi.mocked(fn).mockResolvedValue(undefined);
  vi.mocked(api.resolvePlayableTrack).mockImplementation(async item => item);
  vi.mocked(api.getAudioStreamInfo).mockResolvedValue({ url: "https://example.test/audio", format: "audio/mpeg", quality: "", duration: 180 });
  vi.mocked(api.getPlaybackUrlForHtml5).mockResolvedValue("/audio");
  vi.mocked(api.playerStatus).mockResolvedValue(null);
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
  usePlayerStore.setState({ queue: [], currentIndex: 0, isPlaying: true, playbackOnThisDevice: true, progress: 0, radio: false, radioSeed: null, repeat: "off", shuffle: false, volume: 31, muted: false });
  usePlaybackSettingsStore.setState({ crossfade: false });
});
afterEach(async () => { cleanup(); await Promise.resolve(); delete window.CryonAndroid; vi.unstubAllGlobals(); vi.restoreAllMocks(); });

it("discards an old EOF response after the user selects another track", async () => {
  const oldStatus = deferred<Awaited<ReturnType<typeof api.playerStatus>>>();
  vi.mocked(api.playerStatus).mockReturnValueOnce(oldStatus.promise);
  const { unmount } = renderHook(() => useAudioEngine());
  await act(async () => { await Promise.resolve(); });
  act(() => usePlayerStore.getState().playTrack(first, [first, second, third]));
  await waitFor(() => expect(api.playerStatus).toHaveBeenCalled(), { timeout: 2000 });
  act(() => usePlayerStore.getState().playTrack(second, [first, second, third]));
  await waitFor(() => expect(api.playerPlay).toHaveBeenLastCalledWith(second.id, expect.any(String), 0));
  await act(async () => oldStatus.resolve({ state: "playing", trackId: first.id, positionS: 180, durationS: 180, eof: true }));
  expect(usePlayerStore.getState().currentTrack()?.id).toBe(second.id);
  expect(usePlayerStore.getState().progress).toBe(0);
  unmount();
});

it("stops a late mpv start before switching to the HTML5 engine", async () => {
  const start = deferred<void>();
  vi.mocked(api.playerPlay).mockReturnValueOnce(start.promise);
  const { unmount } = renderHook(() => useAudioEngine());
  await act(async () => { await Promise.resolve(); });
  act(() => usePlayerStore.getState().playTrack(first, [first]));
  await waitFor(() => expect(api.playerPlay).toHaveBeenCalledTimes(1));
  const html5 = song("youtube:second");
  act(() => usePlayerStore.getState().playTrack(html5, [html5]));
  vi.mocked(api.playerStop).mockClear();
  await act(async () => start.resolve());
  await waitFor(() => expect(api.playerStop).toHaveBeenCalled());
  expect(usePlayerStore.getState().currentTrack()?.id).toBe(html5.id);
  unmount();
});

it("adopts the active Android session on mount without stopping or echoing its queue", async () => {
  const nativeStop = vi.fn(), nativeSetQueue = vi.fn(), nativePlay = vi.fn();
  window.CryonAndroid = { nativePlay, nativeStop, nativeSetQueue, nativeGetState: () => JSON.stringify({ trackId: second.id, queue: [first, second], currentIndex: 1, state: "ready", playing: true, autoPlay: true, positionMs: 12000, durationMs: 180000, revision: 10 }) };
  const { unmount } = renderHook(() => useAudioEngine());
  await waitFor(() => expect(usePlayerStore.getState().currentTrack()?.id).toBe(second.id));
  expect(nativeStop).not.toHaveBeenCalled();
  expect(nativeSetQueue).not.toHaveBeenCalled();
  expect(nativePlay).not.toHaveBeenCalled();
  expect(usePlayerStore.getState().progress).toBe(12);
  unmount();
});

it("waits for backend detection before loading a restored desktop track", async () => {
  const available = deferred<boolean>();
  vi.mocked(api.playerBackendAvailable).mockReturnValue(available.promise);
  usePlayerStore.setState({ queue: [first] });
  const { unmount } = renderHook(() => useAudioEngine());
  await act(async () => { await Promise.resolve(); });
  expect(api.getPlaybackUrlForHtml5).not.toHaveBeenCalled();
  await act(async () => available.resolve(true));
  await waitFor(() => expect(api.playerPlay).toHaveBeenCalledWith(first.id, expect.any(String), 0));
  unmount();
});

it("does not undo mute when a delayed HTML5 play starts its fade", async () => {
  const audio = document.createElement("audio");
  vi.stubGlobal("Audio", vi.fn(function () { return audio; }));
  const started = deferred<void>();
  vi.spyOn(audio, "play").mockReturnValue(started.promise);
  vi.mocked(api.playerBackendAvailable).mockResolvedValue(false);
  usePlaybackSettingsStore.setState({ crossfade: true });
  usePlayerStore.setState({ queue: [song("youtube:fade")] });
  const { unmount } = renderHook(() => useAudioEngine());
  await waitFor(() => expect(audio.src).toContain("/audio"));
  act(() => usePlayerStore.setState({ muted: true }));
  await act(async () => started.resolve());
  await act(async () => { await new Promise(done => setTimeout(done, 60)); });
  expect(audio.volume).toBe(0);
  unmount();
});

it("restores volume when advancing while animation frames are suspended", async () => {
  const audio = document.createElement("audio");
  vi.stubGlobal("Audio", vi.fn(function () { return audio; }));
  vi.stubGlobal("requestAnimationFrame", vi.fn(() => 42));
  vi.stubGlobal("cancelAnimationFrame", vi.fn());
  vi.mocked(api.playerBackendAvailable).mockResolvedValue(false);
  usePlaybackSettingsStore.setState({ crossfade: true });
  const a=song("youtube:one"),b=song("youtube:two");
  usePlayerStore.setState({queue:[a,b],currentIndex:0,volume:31,muted:false});
  const {unmount}=renderHook(()=>useAudioEngine());
  await waitFor(()=>expect(audio.src).toContain("/audio"));
  audio.volume=0;
  act(()=>usePlayerStore.getState().playTrack(b,[a,b]));
  await waitFor(()=>expect(api.getPlaybackUrlForHtml5).toHaveBeenCalledWith(b.id));
  await waitFor(()=>expect(audio.volume).toBeCloseTo(0.31));
  unmount();
});

it("ignores Android snapshots older than the last observed transition", async () => {
  window.CryonAndroid = { nativePlay: vi.fn(), nativeStop: vi.fn(), nativeSetQueue: vi.fn() };
  const { unmount } = renderHook(() => useAudioEngine());
  const emit = (revision: number, currentIndex: number) => act(() => window.dispatchEvent(new CustomEvent("cryon:native-playback", { detail: {
    revision, currentIndex, queue: [first, second], trackId: [first, second][currentIndex].id,
    state: "ready", playing: true, autoPlay: true, positionMs: 12000, durationMs: 180000,
  } })));
  emit(12, 1);
  emit(11, 0);
  expect(usePlayerStore.getState().currentTrack()?.id).toBe(second.id);
  unmount();
});
