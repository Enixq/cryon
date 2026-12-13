import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cloud } from "../../../wailsjs/go/models";
import {
  connectSnapshot,
  queueConnectControl,
  executeConnectCommand,
  sendConnectCommand,
  startCloudConnect,
  useConnectStore,
} from "./cloudConnect";
import { usePlayerStore } from "../../store/playerStore";

const api = vi.hoisted(() => ({
  CloudActiveProfile: vi.fn(),
  CloudConnectPrepare: vi.fn(),
  CloudConnectSend: vi.fn(),
  CloudConnectResult: vi.fn(),
  CloudConnectHeartbeatForProfile: vi.fn(),
  CloudConnectDevices: vi.fn(),
  CloudConnectPollForProfile: vi.fn(),
  CloudConnectAck: vi.fn(),
  GetSetting: vi.fn(),
}));
const account = vi.hoisted(() => vi.fn());
vi.mock("../../../wailsjs/go/main/App", () => api);
vi.mock("../api/client", () => ({ currentAccount: account, isWailsRuntime: () => true }));
const song = {
  id: "youtube:song",
  source: "youtube" as const,
  title: "Song",
  artist: "Artist",
  artists: ["Artist"],
  duration: 180,
  accent: "violet" as const,
};
beforeEach(() => {
  vi.clearAllMocks();
  api.CloudConnectDevices.mockResolvedValue([]);
  api.CloudActiveProfile.mockResolvedValue({ id: "profile-a", guest: false });
  useConnectStore.setState({ busy: false, error: "", devices: [], presence: undefined });
  usePlayerStore.setState({
    queue: [song],
    currentIndex: 0,
    isPlaying: false,
    progress: 40,
    volume: 68,
    muted: false,
    repeat: "off",
    shuffle: false,
  });
});
afterEach(() => {
  vi.useRealTimers();
  localStorage.clear();
});
const command = (kind: string) =>
  cloud.ConnectCommand.createFrom({
    id: crypto.randomUUID(),
    kind,
    profileId: "profile-a",
    expiresAt: new Date(Date.now() + 20000).toISOString(),
    arguments: { value: 12 },
  });

describe("Cryon Connect player boundary", () => {
  it("shares identity and metadata without local files, stream URLs or credentials", () => {
    usePlayerStore.setState({
      queue: [song, { ...song, id: "local:C:/private.mp3", source: "local" }],
      currentIndex: 0,
    });
    const s = connectSnapshot();
    expect(s.queue).toHaveLength(1);
    expect(s.queue[0].trackId).toBe("song");
    expect(JSON.stringify(s)).not.toContain("private");
    usePlayerStore.setState({ currentIndex: 1, isPlaying: true });
    expect(connectSnapshot().queue).toHaveLength(0);
    expect(connectSnapshot().playing).toBe(false);
  });
  it("rejects commands from a previous profile and expired commands", async () => {
    const c = command("play");
    c.profileId = "old-profile";
    await expect(executeConnectCommand(c)).rejects.toThrow("stale");
    expect(usePlayerStore.getState().isPlaying).toBe(false);
    c.profileId = "profile-a";
    c.expiresAt = new Date(Date.now() - 1).toISOString();
    await expect(executeConnectCommand(c)).rejects.toThrow("timeout");
  });
  it("executes only typed commands against the local player", async () => {
    await executeConnectCommand(command("play"));
    expect(usePlayerStore.getState().isPlaying).toBe(true);
    await executeConnectCommand(command("pause"));
    expect(usePlayerStore.getState().isPlaying).toBe(false);
    await executeConnectCommand(command("volume"));
    expect(usePlayerStore.getState().volume).toBe(12);
    await expect(executeConnectCommand(command("RunShell"))).rejects.toThrow("execution_failed");
  });
  it("does not acknowledge handoff before an observed playback start", async () => {
    api.CloudConnectPrepare.mockResolvedValue(undefined);
    const c = command("handoff");
    c.arguments.snapshot = cloud.ConnectSnapshot.createFrom({
      queue: [
        { service: "youtube", trackId: "song", title: "Song", artists: ["Artist"], duration: 180 },
      ],
      index: 0,
      position: 42,
      playing: true,
      volume: 50,
      shuffle: false,
      repeat: "all",
    });
    let done = false;
    const pending = executeConnectCommand(c).then(() => {
      done = true;
    });
    await vi.waitFor(() => expect(usePlayerStore.getState().progress).toBe(42));
    expect(done).toBe(false);
    window.dispatchEvent(new CustomEvent("cryon:playback-started", { detail: "youtube:song" }));
    await pending;
    expect(done).toBe(true);
    expect(usePlayerStore.getState().repeat).toBe("all");
  });
  it("retries a lost send response with the same command UUID", async () => {
    api.CloudConnectSend.mockRejectedValueOnce(new Error("lost response")).mockResolvedValueOnce(
      "id",
    );
    api.CloudConnectResult.mockResolvedValue({ status: "completed" });
    await sendConnectCommand("pc", "next");
    expect(api.CloudConnectSend).toHaveBeenCalledTimes(2);
    expect(api.CloudConnectSend.mock.calls[0][0].id).toBe(api.CloudConnectSend.mock.calls[1][0].id);
  });
  it("keeps the final volume during an in-flight command and does not turn an ACK into failure", async () => {
    vi.useFakeTimers();
    useConnectStore.setState({
      busy: true,
      signedIn: true,
      selected: "pc",
      profileId: "profile-a",
    });
    api.CloudConnectSend.mockResolvedValue("id");
    api.CloudConnectResult.mockResolvedValue({ status: "completed" });
    api.CloudConnectDevices.mockRejectedValue(new Error("refresh offline"));
    queueConnectControl("pc", "volume", 10);
    await vi.advanceTimersByTimeAsync(100);
    queueConnectControl("pc", "volume", 20);
    queueConnectControl("pc", "volume", 73);
    useConnectStore.setState({ busy: false });
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.CloudConnectSend.mock.calls.map((c) => c[0].arguments.value)).toEqual([10, 73]);
    expect(useConnectStore.getState().error).toBe("");
  });
  it("does not advertise or poll Cloud players for guests", async () => {
    account.mockResolvedValue({ isGuest: true });
    vi.useFakeTimers();
    const stop = startCloudConnect();
    await vi.advanceTimersByTimeAsync(10000);
    stop();
    expect(api.CloudConnectHeartbeatForProfile).not.toHaveBeenCalled();
    expect(api.CloudConnectPollForProfile).not.toHaveBeenCalled();
  });

  it("keeps local playback running during a temporary Cloud outage", async () => {
    vi.useFakeTimers();
    account.mockResolvedValue({ isGuest: false });
    api.CloudActiveProfile.mockResolvedValue({ id: "profile-a", guest: false });
    api.GetSetting.mockResolvedValue("true");
    api.CloudConnectHeartbeatForProfile
      .mockResolvedValueOnce({ deviceId: "pc", ownerDeviceId: "pc", ownerRevision: 1 })
      .mockRejectedValue(new Error("server offline"));
    api.CloudConnectDevices.mockResolvedValue([]);
    api.CloudConnectPollForProfile.mockResolvedValue([]);
    usePlayerStore.setState({ isPlaying: true });

    const stop = startCloudConnect();
    await vi.advanceTimersByTimeAsync(30_000);

    expect(usePlayerStore.getState().isPlaying).toBe(true);
    expect(useConnectStore.getState().error).toContain("недоступен");
    // Reconnection alone does not interrupt playback. A confirmed transfer to
    // another device still does, so the outage fix preserves handoff semantics.
    api.CloudConnectHeartbeatForProfile.mockResolvedValue({ deviceId: "pc", ownerDeviceId: "pc", ownerRevision: 1 });
    window.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(1000);
    expect(usePlayerStore.getState().isPlaying).toBe(true);
    expect(useConnectStore.getState().error).toBe("");
    api.CloudConnectHeartbeatForProfile.mockResolvedValue({ deviceId: "pc", ownerDeviceId: "phone", ownerRevision: 2 });
    await vi.advanceTimersByTimeAsync(1000);
    expect(usePlayerStore.getState().isPlaying).toBe(false);
    stop();
  });
});
