import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, it, expect, vi } from "vitest";
import * as App from "../../../wailsjs/go/main/App";
import { CloudProfiles } from "./CloudProfiles";
vi.mock("../../../wailsjs/go/main/App", () => ({
  CloudActiveProfile: vi.fn(async () => ({ id: "guest", name: "Гость", guest: true })),
  CloudSavedProfiles: vi.fn(async () => []),
  CloudStatus: vi.fn(async () => ({ state: "synced", pending: 0 })),
  CloudDevices: vi.fn(),
  CloudRevokeDevice: vi.fn(async () => {}),
  CloudHistorySharing: vi.fn(async () => false),
}));
vi.mock("../api/client", () => ({
  isWailsRuntime: () => true,
  currentAccount: vi.fn(async () => ({ isGuest: true })),
  logoutAccount: vi.fn(),
}));
vi.mock("./AccountAccess", () => ({ AccountSecurity: () => null, SavedProfiles: () => null }));
afterEach(cleanup);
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
  it("collapses active sessions and hides revoked ones, including after disconnect", async () => {
    vi.mocked(App.CloudActiveProfile).mockResolvedValue({
      id: "p",
      name: "Arch",
      guest: false,
    } as never);
    vi.mocked(App.CloudDevices).mockResolvedValue([
      { id: "pc", name: "My active PC", status: "active" },
      { id: "old", name: "Old revoked phone", status: "revoked" },
    ] as never);
    render(<CloudProfiles />);
    fireEvent.click(await screen.findByRole("button", { name: "Активные сессии" }));
    expect(await screen.findByText("My active PC")).toBeTruthy();
    expect(screen.queryByText("Old revoked phone")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Скрыть активные сессии" }));
    await waitFor(() => expect(screen.queryByText("My active PC")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Активные сессии" }));
    await screen.findByText("My active PC");
    vi.mocked(App.CloudDevices).mockResolvedValue([
      { id: "pc", name: "My active PC", status: "revoked" },
    ] as never);
    fireEvent.click(screen.getByRole("button", { name: "Отключить" }));
    await waitFor(() => expect(screen.queryByText("My active PC")).toBeNull());
    expect(App.CloudRevokeDevice).toHaveBeenCalledWith("pc");
  });
});
