import { pluralWithCount } from "../lib/format";
import { MusicSourceDiagnostics } from "./MusicDiscoveryDiagnostics";
import { useState, useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import {
  getDJStatus,
  getDJCollectionView,
  refreshDJCollection,
  djPollingOptions,
  djSourceNames,
  djSourceStates,
  djSourceReasons,
} from "../api/intelligence";
import { hasApiV1Runtime } from "../api/v1";

export function IntelligencePanel({ compact = false }: { compact?: boolean }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const [message, setMessage] = useState("");
  const [starting, setStarting] = useState(false);
  const { data: status } = useQuery({
    queryKey: ["intelligenceStatus"],
    queryFn: getDJStatus,
    enabled: hasApiV1Runtime(),
    refetchInterval: 4000,
  });
  const { data: view, error: viewError } = useQuery({
    ...djPollingOptions,
    queryKey: ["djCollection"],
    queryFn: ({ signal }) => getDJCollectionView(signal),
    enabled: hasApiV1Runtime(),
    refetchInterval: 2000,
  });
  const job = view?.job;
  const preparingStages = ["planning", "searching", "ranking", "resolving", "saving"];
  const active = status?.enabled;
  const preparing = preparingStages.includes(job?.stage ?? "");
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!preparing) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [preparing]);
  const remaining = job?.requestDeadlineAt
    ? Math.max(0, Math.ceil((Date.parse(job.requestDeadlineAt) - now) / 1000))
    : undefined;
  const diagnostic = job;
  const stages: Record<string, string> = {
    planning: active ? "DJ определяет стратегию поиска…" : "Строим персональный план…",
    searching: "Инструменты DJ собирают кандидатов…",
    ranking: "Cryon оценивает кандидатов локально…",
    resolving: "Проверяем версии и потоки в музыкальных источниках…",
    saving: "Сохраняем подборку…",
  };
  const label = !status
    ? "Проверяем подключение AI DJ…"
    : !active
      ? "Персональные рекомендации Cryon · без AI API"
      : viewError
        ? "Не удалось обновить подборку. Проверяем соединение…"
        : preparing
          ? stages[diagnostic?.stage ?? ""] || "AI подготавливает музыку…"
          : ["failed", "cancelled"].includes(job?.stage ?? "")
            ? diagnostic?.error ||
              "Предыдущая попытка не завершилась. Запустите поиск для подробной диагностики"
            : view?.updatedAt
              ? job?.engine === "local_ai_strategy"
                ? "Подборка готова · стратегия AI, оценка Cryon"
                : "Персональная подборка готова"
              : "AI подключён. Запустите подборку или радио";
  const start = async () => {
    setStarting(true);
    setMessage("");
    try {
      await refreshDJCollection();
      setMessage("Задача запущена. Здесь появится результат или причина ошибки.");
      await Promise.all([
        client.invalidateQueries({ queryKey: ["intelligenceStatus"] }),
        client.invalidateQueries({ queryKey: ["djCollection"] }),
      ]);
    } catch (e) {
      setMessage((e as Error).message);
    } finally {
      setStarting(false);
    }
  };
  return (
    <section className="rounded-2xl border border-purple-400/20 bg-purple-500/5 p-4 text-sm">
      <div className="text-xs font-semibold uppercase tracking-[.18em] text-purple-300">Cryon DJ</div>
      <h2 className="mt-2 text-xl font-semibold text-white">Музыка под твой вкус</h2>
      <p className="mt-1 max-w-2xl text-slate-400">
        {preparing || ["failed", "cancelled"].includes(job?.stage ?? "")
          ? label
          : "Подобрали продолжение на основе твоих предпочтений и последних прослушиваний."}
      </p>
      {view?.tracks && !preparing && (
        <p className="mt-3 font-medium text-purple-200">
          {pluralWithCount(view.tracks.length, "композиция подобрана", "композиции подобрано", "композиций подобрано")}
        </p>
      )}
      {preparing && remaining !== undefined && Number.isFinite(remaining) && (
        <p role="status" className="mt-1 text-slate-400">
          {remaining > 0
            ? `Ожидаем ответ модели · осталось до ${remaining} с`
            : "Время ожидания модели истекло. Обновляем статус задачи…"}
          {job?.stage === "planning" && remaining > 0
            ? ". Поиск по музыкальным источникам ещё не начат."
            : ""}
        </p>
      )}
      {diagnostic && diagnostic.stage && (
        <details className="mt-4 rounded-xl border border-white/10 bg-black/10 px-3 py-2 text-slate-400">
          <summary className="cursor-pointer font-medium text-slate-300">Подробнее о подборе</summary>
          <div className="mt-3">
          {job?.stage && (
            <p>
              Стратегия: {job.strategySource === "model" ? "AI" : job.strategySource === "cache" ? "сохранённый план AI" : "Cryon"} · запросов к модели: {job.llmCalls ?? 0} · ранжирование Cryon
            </p>
          )}
          {job?.warning && <p className="mt-2">{job.warning}</p>}
          {view?.updatedAt && (
            <p className="mt-1">
              {job?.jobId && job.jobId !== view.jobId ? "Предыдущая подборка" : "Cryon DJ"} · {new Date(view.updatedAt).toLocaleString()}
            </p>
          )}
          {active && (
            <p className="mt-1">
              {status.model} · сегодня {status.usedToday}/{status.dailySegments} попыток · {status.tokensToday} токенов
            </p>
          )}
          Итерация: {diagnostic.iteration ?? 1} · найдено: {diagnostic.found} · допущено к оценке:{" "}
          {diagnostic.candidates} · отбор Cryon: {diagnostic.localAdmitted ?? "—"} · отбор AI: не
          используется · в результате: {diagnostic.selected}
          {diagnostic.requested !== undefined && (
            <p className="mt-1">
              Цель: {diagnostic.requested} · записей проверено на воспроизведение:{" "}
              {diagnostic.resolutionConsidered ?? 0} · доступно: {diagnostic.resolved ?? 0}
            </p>
          )}
          {!!diagnostic.seeds?.length && (
            <details className="mt-2">
              <summary className="cursor-pointer">Музыка, на которой основан поиск</summary>
              {diagnostic.seeds.map((seed, index) => (
                <p key={index}>
                  {seed.artists.join(", ")} — {seed.title}
                </p>
              ))}
              {!!diagnostic.seedArtists?.length && (
                <p className="mt-1">Исполнители: {diagnostic.seedArtists.join(", ")}</p>
              )}
            </details>
          )}
          {!!Object.keys(diagnostic.rejections ?? {}).length && (
            <details className="mt-2">
              <summary className="cursor-pointer">Причины сокращения подборки</summary>
              {Object.entries(diagnostic.rejections ?? {}).map(([reason, count]) => (
                <p key={reason}>
                  {(
                    {
                      no_personal_evidence: "Нет подтверждённого соответствия вкусу",
                      explicit_dislike: "Явный дизлайк",
                      explicit_artist_exclusion: "Исключённый исполнитель",
                      insufficient_metadata_or_identity: "Недостаточно данных о записи",
                      insufficient_score_after_penalties:
                        "Низкая оценка после отрицательных сигналов",
                      artist_diversity: "Ограничение повторов исполнителя",
                      no_playable_version: "Нет воспроизводимой версии",
                      no_matching_playback_version: "Не найдено совпадающих версий",
                      playback_probe_deadline: "Не завершена проверка потока",
                      resolution_reserve_limit: "Предел проверяемого резерва",
                    } as Record<string, string>
                  )[reason] ?? reason}
                  : {count}
                </p>
              ))}
            </details>
          )}
          {!!diagnostic.sources?.length && (
            <details className="mt-2">
              <summary className="cursor-pointer">Источники музыкального поиска</summary>
              <MusicSourceDiagnostics rows={diagnostic.discoverySources ?? []} />
            </details>
          )}
          {!!diagnostic.sources?.length && (
            <details className="mt-2">
              <summary className="cursor-pointer">Источники воспроизведения</summary>
              <p className="mt-1 text-xs">
                Проверяем поток выбранной версии; остальные совпадения сохраняем для переключения
                при ошибке. Время — сумма операций источника.
              </p>
              <div className="mt-2 grid gap-2 sm:grid-cols-2">
                {diagnostic.sources.map((source) => (
                  <div
                    key={source.source}
                    className="min-w-0 rounded-lg border border-white/10 p-2 text-xs"
                  >
                    <p className="font-medium text-slate-200">
                      {djSourceNames[source.source] ?? source.source} ·{" "}
                      {djSourceStates[source.state] ?? source.state}
                    </p>
                    <p>
                      Включён: {source.enabled ? "да" : "нет"} · вход:{" "}
                      {source.auth === "missing" || source.auth === "expired"
                        ? "нужен"
                        : source.auth === "session_present"
                          ? "сессия сохранена"
                          : source.auth === "verified"
                            ? "проверен"
                            : "не требуется"}
                    </p>
                    <p>
                      Поиск: {source.searchAttempted ? "запущен" : "не запускался"} · запросов:{" "}
                      {source.queries} · из кэша: {source.cached ?? 0} · найдено: {source.found} ·
                      совпало: {source.matched}
                    </p>
                    <p>
                      Поток проверен: {source.playable} · без проверки: {source.unchecked ?? 0} · в
                      очереди: {source.chosen} · отклонено: {source.rejected} · {source.elapsedMs}{" "}
                      мс
                    </p>
                    <p>
                      Уникальных записей: {source.unique ?? 0} · Original: {source.original ?? 0} ·
                      Clean: {source.clean ?? 0} · Censored: {source.censored ?? 0} · Radio Edit:{" "}
                      {source.radioEdit ?? 0} · Unknown: {source.unknown ?? 0}
                    </p>
                    {Object.entries(source.reasons ?? {}).map(([reason, count]) => (
                      <p key={reason}>
                        {djSourceReasons[reason] ?? reason}: {count}
                      </p>
                    ))}
                  </div>
                ))}
              </div>
            </details>
          )}
          {(diagnostic.searches ?? []).length > 0 && (
            <details className="mt-2">
              <summary className="cursor-pointer">Как DJ искал музыку</summary>
              {diagnostic.searches.map((search, index) => (
                <p key={index} className="mt-1 break-words">
                  {search.source.split("/")[0]} · «{search.query}» · {search.found} треков ·
                  уникальных: {search.unique ?? search.found} · прошли отбор: {search.accepted ?? 0}{" "}
                  · {search.elapsedMs ?? 0} мс
                  {search.state === "timeout"
                    ? " · источник не уложился во время"
                    : search.state === "cancelled"
                      ? " · ожидание остановлено: кандидатов достаточно"
                      : search.state === "error"
                        ? " · источник недоступен"
                        : ""}
                </p>
              ))}
            </details>
          )}
          </div>
        </details>
      )}
      <div className="mt-3 flex flex-wrap gap-3">
        {status ? (
          <button
            disabled={starting}
            onClick={() => void start()}
            className="rounded-lg bg-purple-500/20 px-3 py-2 text-purple-200 disabled:opacity-40"
          >
            {preparing ? "Перезапустить поиск" : "Подобрать музыку"}
          </button>
        ) : (
          <button onClick={() => navigate("/settings")} className="text-purple-300">
            Настроить AI DJ
          </button>
        )}
        {compact && (
          <button onClick={() => navigate("/collection/cryon-ai")} className="text-purple-300">
            Открыть AI-подборку
          </button>
        )}
      </div>
      {message &&
        !(
          message.startsWith("Задача запущена") &&
          ["ready", "failed", "cancelled"].includes(diagnostic?.stage ?? "")
        ) && (
          <p role="status" className="mt-2 text-slate-300">
            {message}
          </p>
        )}
    </section>
  );
}
