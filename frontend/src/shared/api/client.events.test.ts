import { afterEach, beforeEach, expect, it, vi } from "vitest";
import {
  onFavoritesChanged, onLastFMChanged, onNotificationsChanged, onRecoChanged,
  onSourceStatusChanged, onYandexConnected,
} from "./client";

const subscriptions = [
  ["favorites:changed", onFavoritesChanged],
  ["lastfm:changed", onLastFMChanged],
  ["notifications:changed", onNotificationsChanged],
  ["reco:changed", onRecoChanged],
  ["source:status-changed", onSourceStatusChanged],
  ["yandex:connected", onYandexConnected],
] as const;
const off = vi.fn();
const eventsOn = vi.fn<(name: string, handler: () => void) => () => void>().mockReturnValue(off);

beforeEach(() => {
  vi.clearAllMocks();
  Object.assign(window, { go: { main: { App: {} } }, runtime: { EventsOnMultiple: eventsOn } });
});
afterEach(() => {
  Reflect.deleteProperty(window, "go");
  Reflect.deleteProperty(window, "runtime");
});

it.each(subscriptions)("does not leak %s when unmounted before the runtime loads", async (_name, subscribe) => {
  const handler = vi.fn();
  const unsubscribe = subscribe(handler);
  unsubscribe();
  await import("../../../wailsjs/runtime/runtime");
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(eventsOn).not.toHaveBeenCalled();
  expect(handler).not.toHaveBeenCalled();
});

it.each(subscriptions)("removes %s and ignores events queued after unmount", async (name, subscribe) => {
  const handler = vi.fn();
  const unsubscribe = subscribe(handler);
  await vi.waitFor(() => expect(eventsOn).toHaveBeenCalled());
  expect(eventsOn.mock.calls[0][0]).toBe(name);
  const callback = eventsOn.mock.calls[0][1];
  callback();
  expect(handler).toHaveBeenCalledOnce();
  unsubscribe();
  callback();
  expect(off).toHaveBeenCalledOnce();
  expect(handler).toHaveBeenCalledOnce();
});
