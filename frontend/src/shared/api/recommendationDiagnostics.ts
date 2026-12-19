import { hasApiV1Runtime, request } from "./v1";

export type MusicSourceDiagnostic = {
	rejections?: Record<string,number>;
  name: string;
  provider?: string;
  function?: string;
  queries?: number;
  candidates: number;
  unique?: number;
  original?: number;
  clean?: number;
  censored?: number;
  radioEdit?: number;
  unknown?: number;
  playable?: number;
  selected?: number;
  cached?: number;
  errors?: string[];
};
export type RecommendationDiagnostic = {
  id: string;
  emptyReason?: string;
  warnings?: string[];
  sources: MusicSourceDiagnostic[];
  playbackSources?: MusicSourceDiagnostic[];
};

export async function recommendationDiagnostic(
  kind: string,
): Promise<RecommendationDiagnostic | null> {
  if (!hasApiV1Runtime()) return null;
  return request<RecommendationDiagnostic>(
    `/v1/recommendations/diagnostics?kind=${encodeURIComponent(kind)}`,
  );
}

export function recommendationEmptyReason(
  d: RecommendationDiagnostic | null | undefined,
): string | undefined {
  if (!d?.emptyReason) return undefined;
  switch (d.emptyReason) {
    case "no_verified_playback_version":
      return "Музыка найдена в каталогах, но разрешённые источники не подтвердили доступные потоки.";
    case "no_verified_recent_releases":
      return "Источники пока не подтвердили свежие релизы, подходящие вашему вкусу.";
    case "insufficient_personal_evidence":
      return "Найденной музыке не хватает подтверждённой связи с вашим вкусом. Неподходящие записи исключены.";
    case "only_familiar_artists":
      return "Пока найдены только знакомые исполнители. Для открытий нужны новые исполнители со связью с вашим вкусом.";
    case "only_known_recordings":
      return "Найденные записи уже есть в вашей музыкальной истории или библиотеке.";
  }
  if (d.sources?.some((source) => source.errors?.length)) {
    return "Источники музыки ответили с ошибками или не успели ответить. Попробуйте обновить подборку.";
  }
  switch (d.emptyReason) {
    case "sources_returned_no_candidates":
      return "Источники пока не нашли подходящую музыку. Добавьте любимые треки и обновите подборку.";
    case "all_candidates_invalid_or_blocked":
      return "Найденные записи недоступны для воспроизведения или исключены вашими настройками.";
    case "no_candidates_match_collection_strategy":
      return "Сейчас нет новых записей, подходящих для этой подборки. Уже знакомые и неподходящие треки исключены.";
    default:
      return "Не удалось собрать подборку из доступных музыкальных записей.";
  }
}
