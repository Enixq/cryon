import { useQueries } from "@tanstack/react-query";
import { hasApiV1Runtime } from "../api/v1";
import {
  recommendationDiagnostic,
  type MusicSourceDiagnostic,
} from "../api/recommendationDiagnostics";

export function MusicSourceDiagnostics({ rows }: { rows: MusicSourceDiagnostic[] }) {
  const active = [
    ...new Set(
      rows
        .filter((s) => s.candidates > 0 && s.provider !== "library")
        .map((s) => s.provider ?? s.name),
    ),
  ];
  return (
    <div className="space-y-2 text-xs text-slate-400">
      <p>
        Источников с результатами: {active.length}.{" "}
        {active.length === 1 ? `Все находки — ${active[0]}.` : active.join(", ")}
      </p>
      <p>
        Источников с ошибками или неполным ответом:{" "}
        {new Set(rows.filter((s) => s.errors?.length).map((s) => s.provider ?? s.name)).size}
      </p>
      {rows.map((s) => (
        <div key={s.name} className="rounded border border-white/10 p-2">
          <p className="font-medium text-slate-200">
            {s.provider ?? s.name} · {s.function ?? s.name}
          </p>
          <p>
            Операций поиска: {s.queries ?? 0} · из кэша: {s.cached ?? 0} · кандидатов:{" "}
            {s.candidates} · уникальных фонограмм: {s.unique ?? 0} · выбрано: {s.selected ?? 0}
          </p>
          <p>
            Original: {s.original ?? 0} · Clean: {s.clean ?? 0} · Censored: {s.censored ?? 0} ·
            Radio Edit: {s.radioEdit ?? 0} · Unknown: {s.unknown ?? 0} · потоки: {s.playable ?? 0}
          </p>
          {!!s.errors?.length && (
            <p className="text-amber-300">Ошибки / ограничения: {s.errors.join(", ")}</p>
          )}
        </div>
      ))}
    </div>
  );
}
const collections = [
  ["daily", "Мой микс"],
  ["personal", "Специально для вас"],
  ["weekly", "Открытия недели"],
  ["radar", "Радар"],
] as const;
export function MusicDiscoveryDiagnostics() {
  const queries = useQueries({
    queries: collections.map(([kind]) => ({
      queryKey: ["musicDiscoveryDiagnostic", kind],
      queryFn: () => recommendationDiagnostic(kind),
      enabled: hasApiV1Runtime(),
    })),
  });
  return (
    <section className="mb-5 break-inside-avoid space-y-3 rounded-2xl border border-white/10 p-5">
      <h2 className="font-semibold text-white">Происхождение рекомендаций</h2>
      <p className="text-xs text-slate-400">
        Последнее формирование каждой подборки. Счётчики отражают реальные ответы источников,
        включая частичные результаты.
      </p>
      {collections.map(([kind, label], i) => (
        <details key={kind}>
          <summary className="cursor-pointer text-sm text-slate-300">{label}</summary>
          {queries[i].data ? (
            <>
              <MusicSourceDiagnostics rows={queries[i].data!.sources ?? []} />
              <p className="my-2 text-xs text-slate-300">Воспроизведение</p>
              <MusicSourceDiagnostics rows={queries[i].data!.playbackSources ?? []} />
            </>
          ) : (
            <p className="text-xs text-slate-500">
              Диагностика появится после формирования подборки.
            </p>
          )}
        </details>
      ))}
    </section>
  );
}
