import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { listDailyMix, listNewReleases, listRecommendations, listWeeklyDiscoveries } from "./client";

const methods = [listDailyMix, listNewReleases, listRecommendations, listWeeklyDiscoveries];

beforeEach(() => {
  Reflect.deleteProperty(window, "go");
  Object.assign(window, { __CRYON_BASE__: "http://127.0.0.1:9876" });
});
afterEach(() => {
  Reflect.deleteProperty(window, "__CRYON_BASE__");
  vi.unstubAllGlobals();
});

it.each(methods)("uses native HTTP without Wails for %s", async (load) => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify([{ id: "song", service: "yandex", title: "Song", artists: ["Artist"], durationMs: 180000 }])));
  vi.stubGlobal("fetch", fetch);
  const result = await load(20);
  expect(result).toHaveLength(1);
  expect(fetch.mock.calls[0][0]).toMatch(/^http:\/\/127\.0\.0\.1:9876\/v1\/recommendations/);
});

it.each(methods)("propagates backend errors for %s", async (load) => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: "Источник недоступен" }), { status: 503 })));
  await expect(load(20)).rejects.toThrow("Источник недоступен");
});
