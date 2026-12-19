import { beforeEach, describe, expect, it } from "vitest";
import { switchBrowserProfile } from "./profileSession";
describe("profile browser state", () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  it("keeps A preferences separate from B and restores A", () => {
    localStorage.setItem("theme", "A");
    localStorage.setItem("cryon.server.baseUrl", "device");
    sessionStorage.setItem("cache", "A");
    switchBrowserProfile("A", "B");
    expect(localStorage.getItem("theme")).toBeNull();
    expect(sessionStorage.length).toBe(0);
    expect(localStorage.getItem("cryon.server.baseUrl")).toBe("device");
    localStorage.setItem("theme", "B");
    switchBrowserProfile("B", "A");
    expect(localStorage.getItem("theme")).toBe("A");
    switchBrowserProfile("A", "B");
    expect(localStorage.getItem("theme")).toBe("B");
  });
  it("does not block login on a corrupt target snapshot", () => {
    localStorage.setItem("cryon.profile.B", "invalid");
    localStorage.setItem("theme", "A");
    expect(() => switchBrowserProfile("A", "B")).not.toThrow();
    expect(localStorage.getItem("theme")).toBeNull();
  });
});
