import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  // В web fallback онбординг хранится в localStorage; отключаем его, чтобы
  // сценарии проверяли навигацию, а не приветственное окно.
  await page.addInitScript(() => localStorage.setItem("cryon.setting.ui.onboardingCompleted", "true"));
  await page.goto("/#/");
});

async function playSweaterWeather(page: import("@playwright/test").Page) {
  const search = page.getByPlaceholder("Начните вводить название трека, исполнителя, альбома или плейлист");
  await search.fill("sweater");
  await expect(page.getByRole("heading", { name: "Треки", exact: true })).toBeVisible();

  // Ограничиваемся TrackRow поисковой выдачи: одинаковый заголовок может быть
  // одновременно в панели «Сейчас играет» и в результате поиска.
  const firstTrack = page
    .getByRole("main")
    .getByText("Sweater Weather", { exact: true })
    .locator("xpath=ancestor::div[contains(@class, 'group grid')][1]");
  await firstTrack.hover();
  await firstTrack.getByRole("button", { name: "Воспроизвести" }).click();
  return { search, firstTrack };
}

test("главная открывается и навигация ведёт на основные рабочие экраны", async ({ page }) => {
  await expect(page.getByRole("heading", { name: "Ваша музыка" })).toBeVisible();
  await page.getByRole("link", { name: "Поиск", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Поиск" })).toBeVisible();
  await page.getByRole("link", { name: "Моя музыка", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Моя музыка" })).toBeVisible();
  await page.getByLabel("Моя музыка").getByRole("link", { name: "Плейлисты", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Плейлисты", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "История", exact: true }).last().click();
  await expect(page.getByRole("heading", { name: "История" })).toBeVisible();
});

test("служебная область открывает настройки", async ({ page }) => {
  await page.getByRole("link", { name: "Настройки", exact: true }).click();
  await expect(page).toHaveURL(/#\/settings$/);

  await expect(page.getByRole("tab", { name: "Источники музыки" })).toBeVisible();
  await page.getByRole("link", { name: "Главная", exact: true }).click();
  await page.getByRole("link", { name: "Настройки", exact: true }).click();
  await expect(page).toHaveURL(/#\/settings$/);
});

test("базовый путь: поиск, воспроизведение, избранное и создание плейлиста", async ({ page }) => {
  await page.getByRole("link", { name: "Поиск" }).click();

  const { search, firstTrack } = await playSweaterWeather(page);
  await page.waitForTimeout(50);
  await expect(page.getByLabel("Пауза").first()).toBeVisible();

  await firstTrack.getByRole("button", { name: "Другие действия" }).click();
  const quickActions = page.getByRole("menu");
  await quickActions.getByRole("button", { name: "В избранное" }).click();
  await page.getByRole("link", { name: "Моя музыка", exact: true }).click();
  await page.getByRole("tab", { name: /Избранное/ }).click();
  await expect(page.getByRole("main").getByText("After Dark", { exact: true })).toBeVisible();

  await page.getByRole("link", { name: "Поиск" }).click();
  await search.fill("sweater");
  await firstTrack.getByRole("button", { name: "Другие действия" }).click();
  await page.getByRole("menu").getByRole("button", { name: "Добавить в плейлист" }).click();
  const playlistDialog = page.getByRole("dialog", { name: "Добавить в плейлист" });
  await expect(playlistDialog).toBeVisible();
  await playlistDialog.getByPlaceholder("Новый плейлист").fill("E2E плейлист");
  await playlistDialog.getByRole("button", { name: "Создать и добавить" }).click();
  await expect(playlistDialog).not.toBeVisible();

  await page.getByRole("link", { name: "Моя музыка", exact: true }).click();
  await page.getByLabel("Моя музыка").getByRole("link", { name: "Плейлисты", exact: true }).click();
  await expect(page.getByText("E2E плейлист")).toBeVisible();
});

test("воспроизведённый трек появляется в истории и историю можно очистить", async ({ page }) => {
  await page.getByRole("link", { name: "Поиск" }).click();
  await playSweaterWeather(page);
  await page.waitForTimeout(50);

  await page.getByRole("link", { name: "Моя музыка", exact: true }).click();
  await page.getByLabel("Моя музыка").getByRole("link", { name: "История", exact: true }).click();
  const history = page.getByRole("main");
  await expect(history.getByRole("heading", { name: "История", exact: true })).toBeVisible();
  await expect(history.getByRole("button", { name: "Очистить всю историю" })).toBeVisible();
  await expect(history.getByText("Sweater Weather", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Очистить всю историю" }).click();
  await expect(page.getByText("В этом периоде нет прослушиваний")).toBeVisible();
});
