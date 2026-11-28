import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useCloudLifecycle } from "./useCloudLifecycle";
const api = vi.hoisted(() => ({ CloudResume: vi.fn(async () => {}) }));
const handlers = vi.hoisted(() => new Map<string, () => void>());
vi.mock("../../../wailsjs/go/main/App", () => api);
vi.mock("../api/client", () => ({ isWailsRuntime: () => true, getSetting: vi.fn(async () => "") }));
vi.mock("../../../wailsjs/runtime/runtime", () => ({
  EventsOn: (name: string, handler: () => void) => {
    handlers.set(name, handler);
    return () => handlers.delete(name);
  },
}));
describe("Cloud lifecycle and React projection", () => {
  it("wakes on reconnect/resume and refreshes an open library on Cloud events", async () => {
    let rows = ["Before"];
    function Library() {
      useCloudLifecycle();
      const { data = [] } = useQuery({ queryKey: ["playlists"], queryFn: async () => rows });
      return <div>{data.join(",")}</div>;
    }
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(
      <QueryClientProvider client={queryClient}>
        <Library />
      </QueryClientProvider>,
    );
    await screen.findByText("Before");
    await waitFor(() => expect(handlers.has("cloud:data-changed")).toBe(true));
    rows = ["After"];
    await act(async () => {
      handlers.get("cloud:data-changed")!();
    });
    await screen.findByText("After");
    const initial = api.CloudResume.mock.calls.length;
    fireEvent(window, new Event("online"));
    fireEvent(window, new Event("cryon:foreground"));
    expect(api.CloudResume.mock.calls.length).toBe(initial + 2);
    view.unmount();
    expect(handlers.has("cloud:data-changed")).toBe(false);
    queryClient.clear();
  });
});
