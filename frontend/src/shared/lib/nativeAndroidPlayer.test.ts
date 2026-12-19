import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  delete window.CryonAndroid;
});

describe("Android commands after WebView recreation", () => {
  it("continues the service sequence when the system clock moved backwards", async () => {
    vi.resetModules();
    vi.spyOn(Date, "now").mockReturnValue(1000);
    const resume = vi.fn();
    window.CryonAndroid = {
      nativeGetState: () => JSON.stringify({ commandId: 2_000_000, trackId: "active", playing: false }),
      nativeResume: resume,
    };
    const { resumeNativeAndroidPlayer, pauseNativeAndroidPlayer } = await import("./nativeAndroidPlayer");
    const id = resumeNativeAndroidPlayer();
    expect(id).toBeGreaterThan(2_000_000);
    expect(resume).toHaveBeenCalledWith(id);
    expect(pauseNativeAndroidPlayer()).toBeGreaterThan(id);
  });

  it("still sends commands if a native snapshot is malformed", async () => {
    vi.resetModules();
    window.CryonAndroid = { nativeGetState: () => "not JSON", nativeResume: vi.fn() };
    const { resumeNativeAndroidPlayer } = await import("./nativeAndroidPlayer");
    expect(resumeNativeAndroidPlayer()).toBeGreaterThan(0);
  });

  it("times out an unacknowledged stop even with a frozen wall clock", async () => {
    vi.resetModules();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "performance"] });
    vi.spyOn(Date, "now").mockReturnValue(1000);
    window.CryonAndroid = {
      nativeGetState: () => JSON.stringify({ commandId: 1, trackId: "active", playing: true }),
      nativeStop: vi.fn(),
    };
    const { stopNativeAndroidPlayerAndWait } = await import("./nativeAndroidPlayer");
    const rejected = vi.fn();
    void stopNativeAndroidPlayerAndWait().catch(rejected);
    await vi.advanceTimersByTimeAsync(3100);
    expect(rejected).toHaveBeenCalledWith(expect.objectContaining({ message: "Android player did not acknowledge stop" }));
    vi.clearAllTimers();
  });
});
