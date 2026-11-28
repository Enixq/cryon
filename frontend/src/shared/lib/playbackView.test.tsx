import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, act } from "@testing-library/react";
import { usePlayerStore } from "../../store/playerStore";
import * as connect from "./cloudConnect";
import { playbackView } from "./playbackView";
import { cloud } from "../../../wailsjs/go/models";
import { MobileMiniPlayer } from "../../widgets/MobileMiniPlayer";
vi.mock("../api/client", () => ({
  isWailsRuntime: () => true,
  currentAccount: vi.fn(),
  getLocalCover: vi.fn(),
  addFavorite: vi.fn(),
  removeFavorite: vi.fn(),
}));
const localTrack = {
  id: "youtube:local",
  source: "youtube" as const,
  title: "Local queue",
  artist: "Local",
  duration: 200,
  accent: "violet" as const,
};
const remote = () =>
  cloud.ConnectDevice.createFrom({
    id: "pc",
    name: "My PC",
    platform: "windows",
    online: true,
    remoteEnabled: true,
    capabilities: [
      "play",
      "pause",
      "next",
      "previous",
      "seek",
      "volume",
      "shuffle",
      "repeat",
      "handoff",
    ],
    snapshot: {
      queue: [
        {
          service: "yandex",
          trackId: "remote",
          title: "Remote song",
          artists: ["Remote artist"],
          duration: 180,
          coverUrl: "https://avatars.yandex.net/cover/1000x1000",
        },
      ],
      index: 0,
      position: 30,
      playing: true,
      volume: 42,
      shuffle: false,
      repeat: "off",
    },
  });
beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(100000);
  usePlayerStore.setState({
    queue: [localTrack],
    currentIndex: 0,
    isPlaying: false,
    progress: 9,
    volume: 68,
  });
  connect.useConnectStore.setState({
    signedIn: true,
    selected: "",
    profileId: "profile",
    devices: [remote()],
    devicesReceivedAt: Date.now(),
    presence: cloud.ConnectPresence.createFrom({
      deviceId: "phone",
      ownerDeviceId: "pc",
      ownerRevision: 3,
    }),
    error: "",
    busy: false,
  });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.useRealTimers();
  connect.useConnectStore.setState({
    signedIn: false,
    devices: [],
    selected: "",
    presence: undefined,
  });
});
describe("main player remote presentation", () => {
  it("automatically follows the active PC without copying its queue into the local audio store", () => {
    const local = usePlayerStore.getState();
    const view = playbackView();
    expect(view.remote).toBe(true);
    expect(view.queue[0].title).toBe("Remote song");
    expect(view.queue[0].coverUrl).toContain("avatars.yandex.net");
    expect(view.volume).toBe(42);
    expect(view.isPlaying).toBe(true);
    expect(playbackView(Date.now() + 2000).progress).toBe(32);
    expect(usePlayerStore.getState().queue).toBe(local.queue);
    expect(usePlayerStore.getState().isPlaying).toBe(false);
  });
  it("renders remote metadata in the ordinary mobile mini-player and routes its controls to PC", () => {
    const send = vi.spyOn(connect, "queueConnectControl").mockImplementation(() => {});
    render(<MobileMiniPlayer />);
    expect(screen.getByText("Remote song")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Пауза" }));
    expect(send).toHaveBeenCalledWith("pc", "pause", 0);
    playbackView().setVolume(18);
    expect(send).toHaveBeenCalledWith("pc", "volume", 18);
    expect(usePlayerStore.getState().volume).toBe(68);
    act(() => {
      const d = remote();
      d.snapshot!.playing = false;
      d.snapshot!.position = 36;
      connect.useConnectStore.setState({ devices: [d], devicesReceivedAt: Date.now() });
    });
    expect(screen.getByRole("button", { name: "Воспроизвести" })).toBeTruthy();
    expect(playbackView(Date.now() + 1000).progress).toBe(36);
  });
  it("freezes stale state and refuses to control an offline or revoked player", () => {
    const send = vi.spyOn(connect, "queueConnectControl").mockImplementation(() => {});
    expect(playbackView(Date.now() + 7000).isPlaying).toBe(false);
    expect(playbackView(Date.now() + 7000).unavailable).toBe(true);
    const d = remote();
    d.online = false;
    connect.useConnectStore.setState({ selected: "pc", devices: [d] });
    playbackView().next();
    expect(send).not.toHaveBeenCalled();
    connect.useConnectStore.setState({ devices: [] });
    expect(playbackView().remote).toBe(true);
    expect(playbackView().queue).toEqual([]);
  });
  it("lets the user return to their own queue and never leaks a prior profile target to a guest", () => {
    connect.useConnectStore.setState({ selected: "local" });
    expect(playbackView().queue[0].id).toBe(localTrack.id);
    connect.useConnectStore.setState({ selected: "pc", signedIn: false });
    expect(playbackView().remote).toBe(false);
  });
  it("filters artwork URLs containing credentials, queries or local hosts", () => {
    expect(connect.publicCover("http://127.0.0.1/private")).toBe("");
    expect(connect.publicCover("https://user:pass@avatars.yandex.net/a")).toBe("");
    expect(connect.publicCover("https://avatars.yandex.net/a?token=secret#fragment")).toBe(
      "https://avatars.yandex.net/a",
    );
  });
});
