import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import StatsPage, { periodFilter, group } from "./StatsPage";
import CollectionsPage from "./CollectionsPage";
import { HistoryPage } from "./HistoryPage";
import * as api from "../shared/api/listening";
vi.mock("../shared/api/listening", () => ({
  listeningStats: vi.fn(),
  listeningHistory: vi.fn(),
  smartCollections: vi.fn(),
  previewSmartCollection: vi.fn(),
  saveSmartCollection: vi.fn(),
  deleteSmartCollection: vi.fn(),
}));
vi.mock("../shared/api/v1", () => ({ request: vi.fn().mockResolvedValue([]) }));
vi.mock("../shared/api/client", () => ({
  onHistoryChanged: () => () => {},
  onFavoritesChanged: () => () => {},
  onPlaylistsChanged: () => () => {},
  clearHistory: vi.fn(),
}));
vi.mock("../shared/ui/TrackRow", () => ({ TrackRow: () => null }));
vi.mock("../store/playerStore", () => ({ useTrackListPlayer: () => ({ playTrack: vi.fn() }) }));
const empty = {
  heardMs: 0,
  plays: 0,
  tracks: 0,
  artists: 0,
  albums: 0,
  discoveries: 0,
  newArtists: 0,
  repeated: 0,
  skips: 0,
  legacy: 0,
  tracksTop: [],
  artistsTop: [],
  albumsTop: [],
  genresTop: [],
  discoveriesTop: [],
  newArtistsTop: [],
  days: [],
  hours: [],
};
function mount(ui: React.ReactNode, path = "/") {
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[path]}>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listeningStats).mockResolvedValue(empty);
  vi.mocked(api.listeningHistory).mockResolvedValue([]);
  vi.mocked(api.smartCollections).mockResolvedValue([]);
  vi.mocked(api.previewSmartCollection).mockResolvedValue({ count: 0, tracks: [] });
});
afterEach(cleanup);
it("handles year boundaries and weeks in local time", () => {
  const d = new Date(2025, 11, 31, 16);
  expect(new Date(periodFilter("year", d).fromMs!).getFullYear()).toBe(2025);
  expect(new Date(periodFilter("year", d).fromMs!).getMonth()).toBe(0);
  expect(
    group(
      [
        { label: "2025-04-01", heardMs: 1000, plays: 1 },
        { label: "2025-04-02", heardMs: 2000, plays: 2 },
      ],
      "week",
    ),
  ).toEqual([{ label: "2025-03-31", heardMs: 3000, plays: 3 }]);
});
it("renders empty statistics, switches periods and accepts a date range", async () => {
  mount(<StatsPage />);
  await screen.findByText("История пока пуста");
  fireEvent.click(screen.getByRole("button", { name: "7 дней" }));
  await waitFor(() =>
    expect(api.listeningStats).toHaveBeenCalledWith(periodFilter("7"), expect.any(AbortSignal)),
  );
  fireEvent.click(screen.getByRole("button", { name: "Свои даты" }));
  expect(screen.getByLabelText("Начало периода")).toBeTruthy();
});
it("shows API errors instead of fabricated stats", async () => {
  vi.mocked(api.listeningStats).mockRejectedValue(new Error("offline"));
  mount(<StatsPage />);
  expect((await screen.findByRole("alert")).textContent).toContain("Не удалось загрузить");
});
it("uses distinct real template conditions and keeps the ID after save", async () => {
  vi.mocked(api.saveSmartCollection).mockImplementation(async (d) => ({ ...d, id: "saved" }));
  mount(<CollectionsPage />);
  await screen.findByText("Коллекций пока нет.");
  fireEvent.click(screen.getByRole("button", { name: "Часто слушаю" }));
  await waitFor(() =>
    expect(api.previewSmartCollection).toHaveBeenCalledWith(
      expect.objectContaining({ rules: [{ field: "plays", operator: "gte", value: "5" }] }),
      expect.any(AbortSignal),
    ),
  );
  const save = screen.getByRole("button", { name: "Сохранить условия" });
  await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(save);
  await screen.findByText("Сохранено");
  await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(save);
  await waitFor(() =>
    expect(api.saveSmartCollection).toHaveBeenLastCalledWith(
      expect.objectContaining({ id: "saved" }),
      expect.anything(),
    ),
  );
});
it("passes a selected calendar day and source to paginated history", async () => {
  mount(<HistoryPage />, "/history?date=2025-04-02");
  await waitFor(() =>
    expect(api.listeningHistory).toHaveBeenCalledWith(
      expect.objectContaining({ fromMs: new Date("2025-04-02T00:00:00").getTime(), beforeId: 0 }),
      expect.any(AbortSignal),
    ),
  );
  fireEvent.change(screen.getByLabelText("Источник"), { target: { value: "local" } });
  await waitFor(() =>
    expect(api.listeningHistory).toHaveBeenLastCalledWith(
      expect.objectContaining({ source: "local" }),
      expect.any(AbortSignal),
    ),
  );
});
