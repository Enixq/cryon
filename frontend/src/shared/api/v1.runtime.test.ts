import { afterEach, describe, expect, it, vi } from "vitest";
import { hasApiV1Runtime, request } from "./v1";

afterEach(() => {
  Reflect.deleteProperty(window, "go");
  Reflect.deleteProperty(window, "__CRYON_BASE__");
});

describe("API v1 runtime detection", () => {
  it("enables the desktop Wails API bridge", () => {
    Object.assign(window, { go: { main: { App: {} } } });

    expect(hasApiV1Runtime()).toBe(true);
  });

  it("routes desktop API requests through the bound backend", async () => {
    const callAPI = vi.fn().mockResolvedValue({ status: 200, body: '{"ok":true}' });
    Object.assign(window, { go: { main: { App: { CallAPI: callAPI } } } });

    await expect(request<{ ok: boolean }>("/v1/system/health")).resolves.toEqual({ ok: true });
    expect(callAPI).toHaveBeenCalledWith("GET", "/v1/system/health", "");
  });

  it("enables HTTP API routing when a backend origin is injected", () => {
    Object.assign(window, { __CRYON_BASE__: "http://127.0.0.1:8899/" });

    expect(hasApiV1Runtime()).toBe(true);
  });
});
