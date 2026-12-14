import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { useRecommendationCollections } from "./useRecommendationCollections";

const api = vi.hoisted(() => ({ daily: vi.fn(), weekly: vi.fn(), diagnostic: vi.fn() }));
vi.mock("../api/client", () => ({ listDailyMix: api.daily, listWeeklyDiscoveries: api.weekly }));
vi.mock("../api/recommendationDiagnostics", async (original) => ({
  ...(await original<typeof import("../api/recommendationDiagnostics")>()), recommendationDiagnostic: api.diagnostic,
}));
function renderCollection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  return renderHook(() => useRecommendationCollections(), { wrapper });
}
beforeEach(() => { vi.resetAllMocks(); api.weekly.mockResolvedValue([]); api.diagnostic.mockResolvedValue(null); });

it("keeps pending, successful empty and populated results distinct", async () => {
  let resolve!: (value: never[]) => void;
  api.daily.mockImplementationOnce(() => new Promise<never[]>((done) => { resolve = done; }));
  const { result } = renderCollection();
  expect(result.current[0].status).toBe("loading");
  await act(async () => { resolve([]); });
  await waitFor(() => expect(result.current[0].status).toBe("empty"));
  api.daily.mockResolvedValue([{ id: "local:one" }]);
  act(() => result.current[0].retry());
  await waitFor(() => expect(result.current[0].status).toBe("success"));
});

it("reports source failures with diagnostics rather than asking for favorites", async () => {
  api.daily.mockResolvedValue([]);
  api.diagnostic.mockResolvedValue({ id: "generation", emptyReason: "sources_returned_no_candidates", sources: [{ name: "catalog", errors: ["timeout"] }] });
  const { result } = renderCollection();
  await waitFor(() => expect(result.current[0].status).toBe("sources-error"));
  expect(result.current[0].message).toContain("ошибками");
  expect(result.current[0].diagnostic?.id).toBe("generation");
});

it("keeps request errors and retries explicit", async () => {
  api.daily.mockRejectedValue(new Error("offline"));
  const { result } = renderCollection();
  await waitFor(() => expect(result.current[0].status).toBe("error"));
  expect(result.current[0].message).toContain("подключение");
  expect(result.current[0].message).not.toContain("избранное");
  api.daily.mockResolvedValue([]);
  act(() => result.current[0].retry());
  await waitFor(() => expect(result.current[0].status).toBe("empty"));
});
