import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, it } from "vitest";
import { SettingsPage } from "./SettingsPage";

afterEach(cleanup);

function renderSettings(path = "/settings") {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <SettingsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return queryClient;
}

it("opens real settings directly from category cards", async () => {
  expect(Reflect.get(window, "go")).toBeUndefined();
  const client = renderSettings();
  expect(await screen.findByRole("heading", { name: "Настройки" })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /^Звук/ }));
  expect(screen.getByRole("switch", { name: "Плавный переход между треками" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Открыть эквалайзер" })).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Раздел"), { target: { value: "music" } });
  expect(screen.getByRole("button", { name: "Добавить папку" })).toBeTruthy();
  expect(screen.getByRole("heading", { name: "Где искать и слушать музыку" })).toBeTruthy();
  expect(screen.queryByRole("heading", { name: "Музыкальные сервисы" })).toBeNull();
  client.clear();
});

it("opens only the requested service and keeps the others collapsed", async () => {
  const client = renderSettings("/settings?section=sources");
  expect(await screen.findByRole("heading", { name: "Подключения" })).toBeTruthy();
  const yandex = screen.getByRole("button", { name: /^Яндекс Музыка/ });
  const spotify = screen.getByRole("button", { name: /^Spotify/ });
  expect(yandex.getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(yandex);
  expect(screen.getByRole("button", { name: "Войти в Яндекс Музыку" })).toBeTruthy();
  expect(spotify.getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(spotify);
  expect(yandex.getAttribute("aria-expanded")).toBe("false");
  expect(screen.queryByRole("button", { name: "Войти в Яндекс Музыку" })).toBeNull();
  expect(spotify.getAttribute("aria-expanded")).toBe("true");
  client.clear();
});

it("finds individual services from settings search", () => {
  const client = renderSettings();
  fireEvent.change(screen.getByRole("textbox", { name: "Поиск по настройкам" }), {
    target: { value: "Spotify" },
  });
  fireEvent.click(screen.getByRole("button", { name: /^Spotify/ }));
  expect(screen.getByRole("button", { name: /^Spotify/ }).getAttribute("aria-expanded")).toBe(
    "true",
  );
  expect(screen.getByRole("button", { name: /^Яндекс Музыка/ }).getAttribute("aria-expanded")).toBe(
    "false",
  );
  client.clear();
});

it("opens the system check and exposes the full check action", async () => {
  const client = renderSettings();
  fireEvent.click(screen.getByRole("button", { name: /^Проверка системы/ }));
  expect(screen.getByRole("heading", { name: "Проверка системы" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Проверить всё" })).toBeTruthy();
  client.clear();
});
