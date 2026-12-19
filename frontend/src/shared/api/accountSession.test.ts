import { beforeEach, describe, expect, it, vi } from "vitest";
import { continueAsGuest, currentAccount, loginAccount, registerAccount } from "./client";

describe("account session through Wails bindings", () => {
  let session: { id: string; login: string; email: string; isGuest: boolean } | null;
  let profile: string;

  beforeEach(() => {
    localStorage.clear();
    session = null;
    profile = "guest";
    Object.assign(window, {
      go: { main: { App: {
        CurrentAccount: vi.fn(async () => session),
        CloudActiveProfile: vi.fn(async () => ({ id: profile })),
        LoginAccount: vi.fn(async (login: string, password: string) => {
          if (password === "incorrect") throw new Error("HTTP 401");
          profile = "account";
          return session = { id: profile, login, email: "", isGuest: false };
        }),
        RegisterAccount: vi.fn(async (login: string, email: string) => {
          profile = "account";
          return session = { id: profile, login, email, isGuest: false };
        }),
        ContinueAsGuest: vi.fn(async () => {
          profile = "guest";
          return session = { id: profile, login: "Гость", email: "", isGuest: true };
        }),
      } } },
    });
  });

  it("keeps first launch unauthenticated", async () => {
    expect(await currentAccount()).toBeNull();
  });

  it("recognizes the saved session after login", async () => {
    await loginAccount("alex", "password1");
    expect(await currentAccount()).toMatchObject({ login: "alex", isGuest: false });
  });

  it("recognizes the saved session after registration", async () => {
    await registerAccount("alex", "alex@example.com", "password1");
    expect(await currentAccount()).toMatchObject({ email: "alex@example.com", isGuest: false });
  });

  it("recognizes the guest session without a login", async () => {
    await continueAsGuest();
    expect(await currentAccount()).toMatchObject({ isGuest: true });
  });

  it("keeps failed login unauthenticated and displays a safe error", async () => {
    await expect(loginAccount("alex", "incorrect")).rejects.toThrow("Неверный логин или пароль");
    expect(await currentAccount()).toBeNull();
  });
});
