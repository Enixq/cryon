import { test, expect } from "@playwright/test";
import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { performance } from "node:perf_hooks";

test("measures warm production route navigation with browser fallback data", async ({ page }) => {
  test.skip(process.env.CRYON_UI_LATENCY !== "1", "Explicit isolated UI timing probe");
  const output = "output/playwright/quality-phase2-latency.json";
  expect(existsSync(output), "Preserve the previous timing probe").toBe(false);
  mkdirSync("output/playwright", { recursive: true });
  await page.addInitScript(() => localStorage.setItem("cryon.setting.ui.onboardingCompleted", "true"));
  const begin = performance.now();
  await page.goto("/");
  await expect(page.getByRole("main")).toBeVisible();
  const firstMainVisibleMs = performance.now() - begin;
  const routes = [
    ["Главная", "#/"], ["Поиск", "#/search"], ["Библиотека", "#/library"],
    ["Плейлисты", "#/playlists"], ["Избранное", "#/favorites"], ["История", "#/history"],
  ];
  const observations: { route: string; milliseconds: number }[] = [];
  for (let round = 0; round < 11; round++) {
    for (const [label, hash] of routes) {
      const started = performance.now();
      await page.getByRole("link", { name: label, exact: true }).click();
      await page.waitForURL((url) => url.hash === hash);
      await expect(page.getByRole("main")).toBeVisible();
      await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
      if (round > 0) observations.push({ route: hash, milliseconds: performance.now() - started });
    }
  }
  const sorted = observations.map((v) => v.milliseconds).sort((a, b) => a - b);
  writeFileSync(output, JSON.stringify({
    scope: "Warm routes, production frontend, browser fallback; click + URL + visible main + two animation frames",
    firstMainVisibleMs, samples: sorted.length, medianMs: sorted[Math.floor(sorted.length / 2)],
    p95Ms: sorted[Math.ceil(sorted.length * .95) - 1], maxMs: sorted.at(-1), observations,
  }, null, 2) + "\n");
});
