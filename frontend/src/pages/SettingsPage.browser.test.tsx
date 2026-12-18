import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, it } from "vitest";
import { SettingsPage } from "./SettingsPage";

afterEach(cleanup);

it("opens settings and its tabs without a native bridge", async () => {
  expect(Reflect.get(window, "go")).toBeUndefined();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <SettingsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(await screen.findByRole("heading", { name: "Настройки" })).toBeTruthy();
  for (const name of ["Источники музыки", "Звук и воспроизведение", "Рекомендации и Intelligence", "Приложение", "Библиотека"]) {
    fireEvent.click(screen.getByRole("tab", { name }));
    expect(screen.getByRole("tab", { name }).getAttribute("aria-selected")).toBe("true");
  }
  queryClient.clear();
});
