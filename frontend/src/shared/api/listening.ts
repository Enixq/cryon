import { request } from "./v1";
import { addHistory, isWailsRuntime, listHistory } from "./client";
import { mapTrack, toBackendTrack } from "./mappers";
import type { domain } from "../../../wailsjs/go/models";
import type { Track } from "../types";

export type ListeningOrigin = "manual" | "playlist" | "queue" | "shuffle" | "radio" | "dj" | "autoplay" | "recommendation" | "unknown";
export type ListeningEndReason = "user_skip" | "track_change" | "completed" | "playback_error" | "interrupted" | "recovered";
export type ListeningEvent = {
  origin?: ListeningOrigin;
  requestId?: string;
  endReason?: ListeningEndReason;
  profileId?: string;
  sessionId?: string;
  sequence?: number;
  id: string;
  track: Track;
  startedAtMs: number;
  heardMs: number;
  durationMs: number;
  state: "playing" | "paused" | "completed" | "skipped" | "interrupted";
  offsetMinutes: number;
};
export type RecommendationInteractionStatus =
  | "generated"
  | "delivered"
  | "displayed"
  | "queued"
  | "started"
  | "completed"
  | "skipped"
  | "liked"
  | "disliked";
export type RecommendationInteraction = {
  eventId?: string;
  requestId: string;
  recordingId: string;
  sourceId?: string;
  scenario?: string;
  engineVersion?: string;
  origin?: ListeningOrigin;
  status: RecommendationInteractionStatus;
  sessionId?: string;
  playbackId?: string;
  reason?: string;
  position?: number;
  atMs?: number;
};
export type ListeningRow = {
  rowId: number;
  id: string;
  track: Track;
  playedAtMs: number;
  heardMs: number;
  qualified: boolean;
  state: string;
};
export type StatRank = {
  name: string;
  artist: string;
  track: Track;
  plays: number;
  heardMs: number;
  skips: number;
};
export type StatPoint = { label: string; heardMs: number; plays: number };
export type ListeningStats = {
  heardMs: number;
  plays: number;
  tracks: number;
  artists: number;
  albums: number;
  discoveries: number;
  newArtists: number;
  repeated: number;
  skips: number;
  legacy: number;
  tracksTop: StatRank[];
  artistsTop: StatRank[];
  albumsTop: StatRank[];
  genresTop: StatRank[];
  discoveriesTop: StatRank[];
  newArtistsTop: StatRank[];
  days: StatPoint[];
  hours: StatPoint[];
};
export type SmartRule = { field: string; operator: string; value: string };
export type SmartCollection = {
  id: string;
  title: string;
  match: "all" | "any";
  rules: SmartRule[];
};
export type SmartResult = { count: number; tracks: Track[] };
export type HistoryFilter = {
  fromMs?: number;
  toMs?: number;
  search?: string;
  artist?: string;
  album?: string;
  source?: string;
  beforeId?: number;
};
function query(f: HistoryFilter = {}) {
  return new URLSearchParams(
    Object.entries(f)
      .filter(([, v]) => v !== undefined && v !== "")
      .map(([k, v]) => [k, String(v)]),
  );
}
export const recordListening = async (e: ListeningEvent): Promise<void> => {
  // The browser fallback has no Go listening endpoint. Keep the same visible
  // history contract as the native runtime while the richer event stream is
  // available only when the embedded backend is present.
  if (!isWailsRuntime()) {
    await addHistory(e.track);
    return;
  }
  await request<void>("/v1/listening/events", {
    method: "POST",
    body: JSON.stringify({ ...e, track: toBackendTrack(e.track) }),
    keepalive: true,
  });
};
export const recordRecommendationInteraction = async (event: RecommendationInteraction): Promise<void> => {
  if (!isWailsRuntime()) return;
  await request<void>("/v1/recommendations/interactions", {
    method: "POST",
    body: JSON.stringify(event),
    keepalive: true,
  });
};
export async function listeningHistory(
  f: HistoryFilter = {},
  signal?: AbortSignal,
): Promise<ListeningRow[]> {
  if (!isWailsRuntime()) {
    if (signal?.aborted) return [];
    const rows = await listHistory();
    const queryText = (f.search || "").toLocaleLowerCase();
    return rows
      .filter((row) => {
        const track = row.track;
        const matchesText = !queryText || `${track.title} ${track.artist} ${(track.artists || []).join(" ")}`.toLocaleLowerCase().includes(queryText);
        const matchesArtist = !f.artist || track.artist.toLocaleLowerCase().includes(f.artist.toLocaleLowerCase());
        const matchesAlbum = !f.album || (track.album || "").toLocaleLowerCase().includes(f.album.toLocaleLowerCase());
        return matchesText && matchesArtist && matchesAlbum;
      })
      .map((row, index) => ({ rowId: index + 1, id: row.track.id, track: row.track, playedAtMs: Date.parse(row.playedAt), heardMs: 0, qualified: false, state: "legacy" }));
  }
  const rows = await request<(Omit<ListeningRow, "track"> & { track: domain.Track })[]>(
    `/v1/listening/history?${query(f)}`,
    { signal },
  );
  return rows.map((r) => ({ ...r, track: mapTrack(r.track) }));
}
export async function listeningStats(
  f: HistoryFilter,
  signal?: AbortSignal,
): Promise<ListeningStats> {
  const q = query(f);
  q.set("offsetMinutes", String(-new Date().getTimezoneOffset()));
  const s = await request<ListeningStats>(`/v1/listening/stats?${q}`, { signal });
  for (const key of [
    "tracksTop",
    "artistsTop",
    "albumsTop",
    "genresTop",
    "discoveriesTop",
    "newArtistsTop",
  ] as const)
    s[key] = s[key].map((r) => ({ ...r, track: mapTrack(r.track as unknown as domain.Track) }));
  return s;
}
export const smartCollections = () => request<SmartCollection[]>("/v1/library/smart");
export const saveSmartCollection = (d: SmartCollection) =>
  request<SmartCollection>("/v1/library/smart", { method: "POST", body: JSON.stringify(d) });
export const deleteSmartCollection = (id: string) =>
  request<void>(`/v1/library/smart?id=${encodeURIComponent(id)}`, { method: "DELETE" });
export async function previewSmartCollection(
  d: SmartCollection,
  signal?: AbortSignal,
): Promise<SmartResult> {
  const r = await request<{ count: number; tracks: domain.Track[] }>("/v1/library/smart/preview", {
    method: "POST",
    body: JSON.stringify(d),
    signal,
  });
  return { ...r, tracks: r.tracks.map(mapTrack) };
}
