import { useRecoFeedback } from "../lib/useRecoFeedback";
import { TrackVersions } from "./TrackVersions";
import { Play, Pause, ThumbsDown, ThumbsUp } from "lucide-react";
import type { Track } from "../types";
import { Cover } from "./Cover";
import { formatDuration } from "../lib/format";
import { useTrackCover } from "../lib/useTrackCover";
import { sourceName } from "../sources";
import { cn } from "../lib/cn";
import { TrackQuickActions } from "./TrackQuickActions";
import { ServiceIcon } from "./ServiceIcon";
import { ArtistLink } from "./ArtistLink";
import { useEffect, useRef } from "react";
import { recordRecommendationInteraction } from "../api/listening";

function formatPlayCount(count: number): string {
  return new Intl.NumberFormat("ru", { notation: "compact", maximumFractionDigits: 1 }).format(
    count,
  );
}

interface TrackRowProps {
  track: Track;
  index?: number;
  active?: boolean;
  playing?: boolean;
  onPlay: (track: Track) => void;
  showSource?: boolean;
  showAlbum?: boolean;
  /** Показать кнопку добавления в плейлист (по умолчанию включено). */
  showAddToPlaylist?: boolean;
  /**
   * Оценка рекомендации: 1 — нравится, -1 — не нравится, 0 — не оценён. Если
   * передан onRate — в строке появляются кнопки 👍/👎 (списочный вид подборок).
   */
  score?: number;
  onRate?: (track: Track, score: 1 | -1) => void;
  /** Идёт сохранение оценки — кнопки блокируются, чтобы не двоить запросы. */
  rateDisabled?: boolean;
}

/** Строка трека для списков библиотеки, плейлистов и истории. */
export function TrackRow({
  track,
  index,
  active,
  playing,
  onPlay,
  showSource = true,
  showAlbum = false,
  showAddToPlaylist = true,
  score,
  onRate,
  rateDisabled,
}: TrackRowProps) {
	const rowRef = useRef<HTMLDivElement>(null);
	const displayedEvent = useRef<string | undefined>(undefined);
	useEffect(() => {
		if (!track.recommendationId || !rowRef.current || displayedEvent.current) return;
		const element = rowRef.current;
		const report = () => {
			if (displayedEvent.current) return;
			displayedEvent.current = crypto.randomUUID();
			void recordRecommendationInteraction({
				eventId: displayedEvent.current,
				requestId: track.recommendationId!,
				recordingId: `${track.source}:${track.id}`,
				sourceId: `${track.source}:${track.id}`,
				origin: "recommendation",
				status: "displayed",
				position: index ?? 0,
				atMs: Date.now(),
			});
		};
		if (!("IntersectionObserver" in window)) {
			report();
			return;
		}
		const observer = new IntersectionObserver(
			(entries) => {
				if (entries.some((entry) => entry.isIntersecting && entry.intersectionRatio >= 0.1)) report();
			},
			{ threshold: [0.1] },
		);
		observer.observe(element);
		return () => observer.disconnect();
	}, [index, track.id, track.recommendationId, track.source]);
  const coverUrl = useTrackCover(track);
  const feedback = useRecoFeedback();
  const blocked = feedback.scoreFor(track) < 0;
  const liked = (score ?? 0) > 0;
  const disliked = (score ?? 0) < 0;
  return (
	    <div
	      ref={rowRef}
      data-track-row
      onClick={() => {
        if (!blocked) onPlay(track);
      }}
      data-recommendation-blocked={blocked || undefined}
      className={cn(
        "group grid min-w-0 grid-cols-[20px_minmax(0,1fr)_auto] items-center gap-1 rounded-xl px-2 py-2 transition-colors hover:bg-[color-mix(in_srgb,var(--app-accent)_12%,transparent)] active:bg-[color-mix(in_srgb,var(--app-accent)_16%,transparent)] sm:grid-cols-[40px_minmax(0,1fr)_auto] sm:gap-4 sm:px-3",
        blocked && "opacity-45 [&_[data-track-title]]:line-through",
        active &&
          "bg-[color-mix(in_srgb,var(--app-accent)_14%,transparent)] ring-1 ring-inset ring-[color-mix(in_srgb,var(--app-accent)_28%,transparent)]",
      )}
    >
      {/* Номер / кнопка воспроизведения */}
      <div className="grid h-8 w-5 place-items-center sm:h-10 sm:w-10">
        {index !== undefined && (
          <span className={cn("text-sm tabular-nums text-slate-500", active && "text-[#a855f7]")}>
            {index + 1}
          </span>
        )}
        <button
          onClick={(event) => {
            event.stopPropagation();
            if (!blocked) onPlay(track);
          }}
          className={cn(
            "hidden place-items-center text-white sm:group-hover:grid",
            active && "grid",
          )}
          disabled={blocked}
          aria-label={active && playing ? "Пауза" : "Воспроизвести"}
        >
          {active && playing ? (
            <Pause size={18} fill="currentColor" />
          ) : (
            <Play size={18} fill="currentColor" />
          )}
        </button>
      </div>

      {/* Обложка + название */}
      <div className="flex min-w-0 flex-1 items-center gap-2 sm:gap-3">
        <Cover
          accent={track.accent}
          src={coverUrl}
          alt={track.title}
          className="h-9 w-9 shrink-0 sm:h-10 sm:w-10"
          rounded="rounded-lg"
          iconSize={16}
        />
        <div className="min-w-0 flex-1">
          <div
            data-track-title
            className={cn(
              "whitespace-normal break-words text-[14px] font-medium leading-snug text-white sm:text-[15px]",
              active && "bg-[color-mix(in_srgb,var(--app-accent)_12%,transparent)] text-[#c084fc]",
            )}
          >
            {track.title}
          </div>
          <div className="truncate text-[13px] text-slate-400 sm:text-sm">
            <ArtistLink name={track.artist} />
            {showAlbum && track.album ? ` · ${track.album}` : ""}
          </div>
          {(track.recommendationReason || track.fromCache) && (
            <p
              className="mt-0.5 line-clamp-2 text-xs text-slate-500"
              title={track.recommendationReason}
            >
              {track.fromCache ? "Из кэша · " : ""}
              {track.recommendationReason || "Для прослушивания без сети скачайте трек"}
            </p>
          )}
          <TrackVersions track={track} onPlay={onPlay} />
        </div>
      </div>

      {/* Правая часть */}
      <div className="flex shrink-0 items-center gap-1 sm:gap-4">
        {/* Оценка рекомендации. Видна по наведению, но остаётся видимой, если
            оценка уже стоит — иначе непонятно, что было нажато. «Нравится» ещё и
            кладёт трек в избранное (см. useRecoFeedback). */}
        {onRate && (
          <div
            className={cn(
              "hidden items-center gap-1 transition-opacity sm:flex",
              liked || disliked ? "opacity-100" : "opacity-0 group-hover:opacity-100",
            )}
          >
            <button
              onClick={(event) => {
                event.stopPropagation();
                onRate(track, 1);
              }}
              disabled={rateDisabled}
              aria-pressed={liked}
              aria-label={liked ? "Убрать «нравится»" : "Нравится — больше такого"}
              title={liked ? "Убрать «нравится»" : "Нравится — больше такого"}
              className={cn(
                "grid h-8 w-8 place-items-center rounded-full transition-colors disabled:opacity-50",
                liked
                  ? "bg-[#a855f7] text-white shadow-lg shadow-[#a855f7]/40"
                  : "text-slate-400 hover:bg-white/10 hover:text-white",
              )}
            >
              <ThumbsUp size={15} fill={liked ? "currentColor" : "none"} />
            </button>
            <button
              onClick={(event) => {
                event.stopPropagation();
                onRate(track, -1);
              }}
              disabled={rateDisabled}
              aria-pressed={disliked}
              aria-label={disliked ? "Убрать «не нравится»" : "Не нравится — меньше такого"}
              title={disliked ? "Убрать «не нравится»" : "Не нравится — меньше такого"}
              className={cn(
                "grid h-8 w-8 place-items-center rounded-full transition-colors disabled:opacity-50",
                disliked
                  ? "bg-rose-500 text-white shadow-lg shadow-rose-500/40"
                  : "text-slate-400 hover:bg-white/10 hover:text-white",
              )}
            >
              <ThumbsDown size={15} fill={disliked ? "currentColor" : "none"} />
            </button>
          </div>
        )}
        {showSource && (
          <span
            className="hidden items-center gap-1.5 text-xs text-slate-500 sm:inline-flex"
            title={sourceName(track.source)}
          >
            <ServiceIcon id={track.source} size={16} />
            <span className="hidden md:inline">{sourceName(track.source)}</span>
          </span>
        )}
        {showAddToPlaylist && <TrackQuickActions track={track} />}
        <div className="flex shrink-0 flex-col items-end leading-tight">
          {track.playCount ? (
            <span className="hidden text-[11px] tabular-nums text-slate-500 sm:inline">
              ▶ {formatPlayCount(track.playCount)}
            </span>
          ) : null}
          <span className="w-9 text-right text-[13px] tabular-nums text-slate-400 sm:w-10 sm:text-sm">
            {formatDuration(track.duration)}
          </span>
        </div>
      </div>
      {onRate && (
        <div
          className="col-start-2 col-end-4 flex gap-2 sm:hidden"
          onClick={(event) => event.stopPropagation()}
        >
          <button
            type="button"
            onClick={() => onRate(track, 1)}
            disabled={rateDisabled}
            aria-label="Нравится — больше такого"
            aria-pressed={liked}
            className={cn(
              "grid h-8 w-10 place-items-center rounded-full",
              liked ? "text-[#c084fc]" : "text-slate-400",
            )}
          >
            <ThumbsUp size={16} />
          </button>
          <button
            type="button"
            onClick={() => onRate(track, -1)}
            disabled={rateDisabled}
            aria-label="Не нравится — меньше такого"
            aria-pressed={disliked}
            className={cn(
              "grid h-8 w-10 place-items-center rounded-full",
              disliked ? "text-rose-400" : "text-slate-400",
            )}
          >
            <ThumbsDown size={16} />
          </button>
        </div>
      )}
    </div>
  );
}
