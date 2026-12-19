import { describe, expect, it, vi } from "vitest";
import { ListeningSession } from "./listeningSession";
import type { Track } from "../shared/types";
const track: Track = {
  id: "local:one",
  source: "local",
  title: "Song",
  artist: "Artist",
  duration: 180,
  accent: "violet",
};
describe("listening sessions", () => {
  it("counts progress conservatively across pause, buffering, seeks and long polling gaps", () => {
    const send = vi.fn().mockResolvedValue(undefined);
    const s = new ListeningSession(send);
    s.start(track, 0, 0);
    s.observe(1, true, 180, 1000);
    s.observe(2, true, 180, 2000);
    s.observe(2, false, 180, 3000);
    s.observe(2, false, 180, 8000);
    s.observe(2, true, 180, 9000);
    s.observe(3, true, 180, 10000);
    s.observe(150, true, 180, 10100);
    s.observe(151, true, 180, 11100);
    s.observe(170, true, 180, 50000);
    s.observe(171, true, 180, 51000);
    s.finish("skipped");
    expect(send.mock.calls[send.mock.calls.length - 1]?.[0]).toMatchObject({
      heardMs: 5000,
      state: "skipped",
    });
  });
  it("does not duplicate playing callbacks; preserves identity on fallback and starts a new ID on repeat", () => {
    const send = vi.fn().mockResolvedValue(undefined);
    const s = new ListeningSession(send);
    s.start(track, 0, 0);
    s.start({ ...track }, 0, 10);
    expect(send).toHaveBeenCalledTimes(1);
    const id = send.mock.calls[0][0].id;
    s.observe(1, true, 180, 1000);
    const fallback = { ...track, id: "youtube:two", source: "youtube" as const };
    s.replaceSource(fallback);
    s.start(fallback, 1, 1001);
    s.observe(1, true, 180, 2000);
    s.observe(2, true, 180, 3000);
    s.finish("completed");
    expect(send.mock.calls[send.mock.calls.length - 1]?.[0]).toMatchObject({
      id,
      heardMs: 2000,
      state: "completed",
      track: { id: fallback.id },
    });
    s.start(fallback, 0, 4000);
    expect(send.mock.calls[send.mock.calls.length - 1]?.[0].id).not.toBe(id);
  });
  it("survives transient transport failures with cumulative heartbeats", async () => {
    const send = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined);
    const s = new ListeningSession(send);
    s.start(track, 0, 0);
    for (let i = 1; i <= 6; i++) s.observe(i, true, 180, i * 1000);
    s.finish("interrupted");
    await Promise.resolve();
    expect(send.mock.calls[send.mock.calls.length - 1]?.[0]).toMatchObject({
      heardMs: 6000,
      state: "interrupted",
    });
  });
});
