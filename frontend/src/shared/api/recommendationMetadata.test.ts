import { afterEach, expect, it, vi } from "vitest";
import { mapTrack, toBackendTrack } from "./mappers";
import { reportDJEvent } from "./intelligence";
import type { domain } from "../../../wailsjs/go/models";

afterEach(() => {
  vi.unstubAllGlobals();
  delete (window as Window & { __CRYON_BASE__?: string }).__CRYON_BASE__;
});

it("retains genre, tags and recording identity across a playback feedback round trip", async () => {
  (window as Window & { __CRYON_BASE__?: string }).__CRYON_BASE__ = "http://localhost:9999";
  const raw = {
    id: "song",
    service: "local",
    title: "Song",
    artists: ["Artist"],
    genre: "rock",
    tags: ["indie"],
    isrc: "USAAA2600001",
    recommendationId: "request",
    playableKind: "stream",
    versionInfo: { kind: "unknown", contentRating: "explicit", source: "deezer", confidence: 1 },
    discoverySources: ["deezer", "lastfm"],
    playbackReason: "Matched recording; stream checked",
    alternatives: [
      {
        id: "clean",
        service: "yandex",
        title: "Song (Clean)",
        artists: ["Artist"],
        versionInfo: { kind: "clean", contentRating: "clean", confidence: 0.8 },
        availability: "unchecked",
      },
    ],
  } as domain.Track;
  const track = mapTrack(raw);
  expect(toBackendTrack(track)).toMatchObject(raw);
  const fetcher = vi.fn(async () => new Response(JSON.stringify({ ok: true })));
  vi.stubGlobal("fetch", fetcher);
  reportDJEvent(track, "artist_opened");
  reportDJEvent(track, "playback_started");
  await Promise.resolve();
  const bodies = fetcher.mock.calls.map((c) =>
    JSON.parse((c as unknown as [string, RequestInit])[1].body as string),
  );
  expect(bodies.map((b) => b.event.kind)).toEqual(["artist_opened", "playback_started"]);
  expect(bodies[0].track).toMatchObject(raw);
  expect(bodies[0].event.recommendation_id).toBe("request");
});
