import { expect, test } from "@playwright/test";
import { appendFileSync, closeSync, existsSync, mkdirSync, openSync } from "node:fs";
import { join } from "node:path";
import { performance } from "node:perf_hooks";

test("records memory during repeated production UI navigation after warmup", async ({ page }) => {
  const seconds = Number(process.env.CRYON_UI_SOAK_SECONDS || 0);
  test.skip(seconds < 60 || seconds > 43200, "Explicit 60..43200 second UI audit");
  test.setTimeout((seconds + 120) * 1000);
  mkdirSync("output/playwright", { recursive: true });
  const runName = process.env.CRYON_UI_RUN_NAME || "";
  expect(runName).toMatch(/^[a-z0-9-]*$/);
  const output = join("output/playwright", `quality-phase2-memory-${seconds}${runName ? `-${runName}` : ""}.jsonl`);
  expect(existsSync(output), "Preserve the previous audit before restarting").toBe(false);
  closeSync(openSync(output, "wx"));
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.addInitScript(() => localStorage.setItem("cryon.setting.ui.onboardingCompleted", "true"));
  await page.goto("/");
  const routes = ["Главная", "Поиск", "Библиотека", "Плейлисты", "Избранное", "История", "Настройки"];
  async function navigate(label: string) {
    if (label === "Настройки") {
      await page.getByRole("button", { name: "Настроить сервисы", exact: true }).click();
      for (const tab of ["Музыка", "Подключения", "Звук", "Диагностика", "Общее"]) {
        await page.getByRole("tab", { name: tab, exact: true }).click();
        await expect(page.getByRole("tab", { name: tab, exact: true })).toHaveAttribute("aria-selected", "true");
      }
    } else {
      await page.getByRole("link", { name: label, exact: true }).click();
    }
    await expect(page.getByRole("main")).toBeVisible();
  }
  // Load lazy chunks and initialize the same routes before comparing heaps.
  for (const label of routes) await navigate(label);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Performance.enable");
  const begin = performance.now();
  async function sample(stage: string, cycles: number) {
    const heap = await cdp.send("Runtime.getHeapUsage");
    const dom = await cdp.send("Memory.getDOMCounters");
    const performanceMetrics = await cdp.send("Performance.getMetrics");
    appendFileSync(output, JSON.stringify({
      stage, elapsedSeconds: (performance.now() - begin) / 1000, cycles,
      heap, dom, performance: performanceMetrics.metrics,
      pageErrors: errors.length,
      route: new URL(page.url()).hash,
    }) + "\n");
  }
  await cdp.send("HeapProfiler.collectGarbage");
  await sample("warm-after-gc", 0);
  let cycles = 0;
  let nextSample = 30;
  while (performance.now() - begin < seconds * 1000) {
    await navigate(routes[cycles % routes.length]);
    cycles++;
    expect(errors).toEqual([]);
    if ((performance.now() - begin) / 1000 >= nextSample) {
      await sample("navigating", cycles);
      // Controlled checkpoints are separate from normal uncollected samples.
      await cdp.send("HeapProfiler.collectGarbage");
      await sample("after-gc", cycles);
      nextSample += 30;
    }
    await page.waitForTimeout(Math.min(10_000, Math.max(0, seconds * 1000 - (performance.now() - begin))));
  }
  await cdp.send("HeapProfiler.collectGarbage");
  await sample("completed-after-gc", cycles);
  expect(errors).toEqual([]);
  await cdp.detach();
});
