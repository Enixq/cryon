import { afterEach, describe, expect, it, vi } from "vitest";
import { ListeningOutbox } from "./listeningOutbox";
import type { ListeningEvent } from "../shared/api/listening";
const event: ListeningEvent = {
  id: "event",
  sessionId: "session",
  sequence: 1,
  track: {
    id: "local:one",
    source: "local",
    title: "Song",
    artist: "Artist",
    duration: 180,
    accent: "violet",
  },
  startedAtMs: 1,
  heardMs: 18000,
  durationMs: 180000,
  offsetMinutes: 0,
  state: "playing",
};
afterEach(() => {
  vi.useRealTimers();
  localStorage.clear();
});
describe("durable listening delivery", () => {
  it("recovers an interrupted checkpoint after restart without adding wall time", async () => {
    const first = new ListeningOutbox(vi.fn().mockResolvedValue(undefined));
    first.checkpoint(event);
    await first.flush();
    const send = vi.fn().mockResolvedValue(undefined);
    const restored = new ListeningOutbox(send);
    await restored.flush();
    expect(send).toHaveBeenCalledWith(
      expect.objectContaining({ id: "event", sequence: 2, heardMs: 18000, state: "interrupted" }),
    );
    const third = vi.fn();
    await new ListeningOutbox(third).flush();
    expect(third).not.toHaveBeenCalled();
  });
  it("retains a failed terminal event across restart and retries with its original ID", async () => {
    vi.useFakeTimers();
    const failing = vi.fn().mockRejectedValue(new Error("offline"));
    const box = new ListeningOutbox(failing);
    box.checkpoint({ ...event, state: "completed", sequence: 8 });
    await box.flush();
    const send = vi.fn().mockResolvedValue(undefined);
    await new ListeningOutbox(send).flush();
    expect(send).toHaveBeenCalledWith(
      expect.objectContaining({ id: "event", sequence: 8, state: "completed" }),
    );
  });
  it("an old acknowledgement cannot erase a newer cumulative terminal update", async () => {
    let done!: () => void;
    const send = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            done = resolve;
          }),
      )
      .mockResolvedValue(undefined);
    const box = new ListeningOutbox(send);
    box.checkpoint(event);
    const flight = box.flush();
    box.checkpoint({ ...event, sequence: 2, heardMs: 35000, state: "skipped" });
    done();
    await flight;
    await box.flush();
    expect(send.mock.calls[1][0]).toMatchObject({ sequence: 2, heardMs: 35000, state: "skipped" });
  });
});
