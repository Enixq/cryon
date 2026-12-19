import { request } from "./v1";
import { mapTrack } from "./mappers";
import type { domain } from "../../../wailsjs/go/models";
import type { Track } from "../types";

export type UniverseNode = {
  id: string; name: string; kind: "artist" | "album";
  provider?: string; externalId?: string; externalUrl?: string;
  identity: string; artworkUrl?: string; tracks?: Track[];
  release?: { id: string; service: string; title: string; artist?: string; artworkUrl?: string };
};
export type UniverseEdge = {
  id: string; from: string; to: string;
  kind: "credit" | "similar" | "release" | "recommendation";
  provider: string; externalId?: string; externalUrl?: string;
  evidence: string; fetchedAtMs: number; match?: number; matchKind?: string;
};
export type UniverseGraph = {
  rootId: string; nodes: UniverseNode[]; edges: UniverseEdge[];
  fetchedAtMs: number; cached: boolean; stale: boolean; warnings?: string[];
};
export async function universeArtist(artist: string, signal?: AbortSignal, refresh = false): Promise<UniverseGraph> {
  const params = new URLSearchParams({ artist });
  if (refresh) params.set("refresh", "true");
  const graph = await request<UniverseGraph>(`/v1/universe/artist?${params}`, { signal });
  return { ...graph, nodes: graph.nodes.map((n) => ({ ...n, tracks: n.tracks?.map((t) => mapTrack(t as unknown as domain.Track)) })) };
}
