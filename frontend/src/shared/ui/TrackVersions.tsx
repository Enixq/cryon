import type { Track } from "../types";

export function TrackVersions({ track, onPlay }: { track: Track; onPlay: (t: Track) => void }) {
  if (!track.versionInfo?.kind && !track.versionInfo?.contentRating && !track.discoverySources?.length) return null;
  const alternatives = track.alternatives ?? [];
  return (
    <details className="mt-1 text-xs text-slate-400" onClick={(e) => e.stopPropagation()}>
      <summary className="cursor-pointer">
        {track.versionInfo?.kind || "unknown"} · {track.versionInfo?.contentRating || "unknown"} ·
        версии ({alternatives.length})
      </summary>
      <p className="my-1">
        Найдено: {track.discoverySources?.join(", ") || "локальная библиотека"}. Воспроизведение:{" "}
        {track.source}.
      </p>
      <p className="my-1">{track.playbackReason ?? "Оригинальность не подтверждена"}</p>
      {alternatives.map((v) => (
        <button
          key={`${v.service}:${v.id}`}
          className="my-1 block w-full rounded bg-white/5 p-2 text-left disabled:opacity-50"
          disabled={v.availability === "unplayable"}
          onClick={() =>
            onPlay({
              ...track,
              id: `${v.service}:${v.id}`,
              source: v.service,
              forcedSource: true,
              title: v.title,
              artists: v.artists,
              artist: v.artists.join(", "),
              primaryArtist: v.artists[0],
              album: v.album,
              releaseDate: v.releaseDate,
              isrc: v.isrc,
              duration: (v.durationMs ?? 0) / 1000,
              versionInfo: v.versionInfo,
              playbackReason: v.reason,
            })
          }
        >
          {v.title} · {v.service} · {v.versionInfo.kind} / {v.versionInfo.contentRating}
          <span className="block text-slate-500">
            Сведения: {v.versionInfo.source || v.service} · уверенность в метаданных: {Math.round(v.versionInfo.confidence * 100)}% ·{" "}
            {v.album} · {v.isrc || "ISRC неизвестен"} ·{" "}
            {v.availability === "playable"
              ? "поток проверен"
              : v.availability === "unplayable"
                ? "недоступен / исключён настройками"
                : "поток будет проверен при запуске"}
          </span>
        </button>
      ))}
    </details>
  );
}
