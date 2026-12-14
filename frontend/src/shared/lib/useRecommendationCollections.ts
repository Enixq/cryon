import { useQuery } from "@tanstack/react-query";
import { listDailyMix, listWeeklyDiscoveries } from "../api/client";
import { recommendationDiagnostic, recommendationEmptyReason, type RecommendationDiagnostic } from "../api/recommendationDiagnostics";
import type { SmartPlaylistMeta } from "./smartPlaylists";

export type RecommendationCollection = SmartPlaylistMeta & {
  status: "loading" | "success" | "empty" | "sources-error" | "error";
  diagnostic: RecommendationDiagnostic | null;
  message?: string;
  retry: () => void;
};

async function loadCollection(fetchTracks: () => Promise<SmartPlaylistMeta["tracks"]>, kind: string) {
  let error: unknown = null;
  let tracks: SmartPlaylistMeta["tracks"] = [];
  try { tracks = await fetchTracks(); } catch (failure) { error = failure; }
  const diagnostic = await recommendationDiagnostic(kind).catch(() => null);
  return { tracks, diagnostic, error };
}

// Track data and its diagnostic belong to the same fetch, including failures.
export function useRecommendationCollections(enabled = true): RecommendationCollection[] {
  const daily = useQuery({
    queryKey: ["collection", "m1"],
    queryFn: () => loadCollection(() => listDailyMix(40), "daily"),
    staleTime: 300000, retry: false, enabled,
  });
  const weekly = useQuery({
    queryKey: ["collection", "m4"],
    queryFn: () => loadCollection(() => listWeeklyDiscoveries(40), "weekly"),
    staleTime: 300000, retry: false, enabled,
  });
  function collection(query: typeof daily, meta: Omit<SmartPlaylistMeta, "tracks">): RecommendationCollection {
    const tracks = query.data?.tracks ?? [];
    const diagnostic = query.data?.diagnostic ?? null;
    const sourcesFailed = diagnostic?.sources?.some((source) => source.errors?.length);
    const failed = query.isError || Boolean(query.data?.error);
    const status = query.isPending ? "loading" : tracks.length ? "success" : sourcesFailed ? "sources-error" : failed ? "error" : "empty";
    return { ...meta, tracks, diagnostic, status,
      message: failed && !sourcesFailed ? "Не удалось загрузить подборку. Проверьте подключение и повторите попытку." : recommendationEmptyReason(diagnostic),
      retry: () => { void query.refetch(); },
    };
  }
  return [
    collection(daily, { id: "rec-mix-day", title: "Мой микс", description: "Любимая музыка и близкие к вашему вкусу записи", accent: "violet" }),
    collection(weekly, { id: "rec-discoveries-week", title: "Открытия недели", description: "Новые исполнители с учётом вашего музыкального вкуса", accent: "cyan" }),
  ];
}
