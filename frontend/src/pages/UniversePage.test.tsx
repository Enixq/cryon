import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import UniversePage from "./UniversePage";

const api = vi.hoisted(() => ({
  universeArtist: vi.fn(),
  relatedTracks: vi.fn(),
  playTrack: vi.fn(),
}));

vi.mock("../shared/api/universe", () => ({ universeArtist: api.universeArtist }));
vi.mock("../shared/api/v1", () => ({ hasApiV1Runtime: () => true, relatedTracksV1: api.relatedTracks }));
vi.mock("../store/playerStore", () => ({
  useTrackListPlayer: () => ({ playTrack: api.playTrack }),
}));

const track = {
  id: "t1",
  title: "Catalog song",
  artist: "Radiohead",
  artists: ["Radiohead", "Guest Artist"],
  source: "local",
  duration: 180,
  accent: "cyan",
};

beforeEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
  api.universeArtist.mockResolvedValue({
    rootId: "root",
    cached: false,
    stale: false,
    fetchedAtMs: 123,
    nodes: [
      { id: "root", name: "Radiohead", kind: "artist", identity: "unresolved-query", tracks: [track] },
      { id: "guest", name: "Guest Artist", kind: "artist", identity: "unresolved-credit", provider: "local" },
      { id: "album", name: "Catalog album", kind: "album", identity: "provider-id", provider: "local", release: { id: "a1", service: "local", title: "Catalog album" } },
    ],
    edges: [
      { id: "e1", from: "root", to: "guest", kind: "credit", provider: "local", evidence: "Shared recording", fetchedAtMs: 123 },
      { id: "e2", from: "root", to: "album", kind: "release", provider: "local", evidence: "Catalog release", fetchedAtMs: 123 },
    ],
  });
  api.relatedTracks.mockResolvedValue([{ ...track, id: "t2", artist: "Recommended Artist", primaryArtist: "Recommended Artist", recommendationReason: "profile" }]);
});

function mount() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/universe?artist=Radiohead"]}>
        <UniversePage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

it("builds factual catalog nodes and separates Intelligence recommendations", async () => {
  mount();
  expect(await screen.findByText("Guest Artist")).toBeTruthy();
  expect(screen.getAllByText("Участие в записи").length).toBeGreaterThan(0);
  fireEvent.click(screen.getByLabelText("Добавить рекомендации Intelligence"));
  expect(await screen.findByText("Recommended Artist")).toBeTruthy();
  expect(screen.getAllByText("Рекомендация Cryon").length).toBeGreaterThan(0);
  fireEvent.change(screen.getByLabelText("Тип связи"), { target: { value: "release" } });
  expect(screen.getByText("Catalog album")).toBeTruthy();
  expect(screen.queryByText("Recommended Artist")).toBeNull();
});

it("starts playback from the selected Universe artist", async () => {
  mount();
  await screen.findByRole("button", { name: "Открыть узел Radiohead" });
  fireEvent.click(screen.getByRole("button", { name: "Слушать" }));
  await waitFor(() => expect(api.playTrack).toHaveBeenCalledWith(track, [track]));
});
