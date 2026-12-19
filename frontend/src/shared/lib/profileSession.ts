// Keep device controls while restoring only the selected profile's browser state.
export function switchBrowserProfile(previous: string, next: string) {
  if (previous === next) return;
  const keep = (key: string) =>
    key.startsWith("cryon.device.") ||
    key === "cryon.server.baseUrl" ||
    key.startsWith("cryon.profile.");
  const snapshot: Record<string, string> = {};
  for (const key of Object.keys(localStorage))
    if (!keep(key)) snapshot[key] = localStorage.getItem(key)!;
  localStorage.setItem("cryon.profile." + previous, JSON.stringify(snapshot));
  let saved: Record<string, string> = {};
  try {
    const raw = JSON.parse(localStorage.getItem("cryon.profile." + next) || "{}");
    if (raw && typeof raw === "object" && !Array.isArray(raw)) saved = raw;
  } catch {
    /* A corrupt UI snapshot must not prevent login. */
  }
  for (const key of Object.keys(snapshot)) localStorage.removeItem(key);
  for (const [key, value] of Object.entries(saved))
    if (!keep(key) && typeof value === "string") localStorage.setItem(key, value);
  sessionStorage.clear();
}
export function requestAccountLogin() {
  window.dispatchEvent(new Event("cryon:account-login"));
}
