import { render, screen, waitFor } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { CloudProfiles } from "./CloudProfiles";
vi.mock("../../../wailsjs/go/main/App", () => ({
  CloudActiveProfile: vi.fn(async () => ({ id: "guest", name: "Гость", guest: true })),
  CloudSavedProfiles: vi.fn(async () => []),
  CloudHistorySharing: vi.fn(async () => false),
}));
vi.mock("../api/client", () => ({
  currentAccount: vi.fn(async () => ({ isGuest: true })),
  logoutAccount: vi.fn(),
}));
describe("account settings", () => {
  it("has no server address or second login form", async () => {
    render(<CloudProfiles />);
    await waitFor(() => expect(screen.getByText("Гостевой профиль")).toBeTruthy());
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByPlaceholderText("Логин")).toBeNull();
    expect(screen.queryByPlaceholderText("Пароль")).toBeNull();
    expect(screen.getByRole("button", { name: "Войти в аккаунт" })).toBeTruthy();
    expect(document.body.textContent).not.toContain("144.31.");
  });
});
