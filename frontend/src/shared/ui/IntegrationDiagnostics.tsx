import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, CircleAlert, CircleDashed, CircleX, RefreshCw } from "lucide-react";
import { getIntegrationDiagnostics, type IntegrationCheck } from "../api/integrationDiagnostics";
import { hasApiV1Runtime } from "../api/v1";
import { sourceName } from "../sources";
import type { SourceId } from "../types";

const stateLabel: Record<IntegrationCheck["state"], string> = {
  ready: "Работает",
  limited: "Частично",
  not_configured: "Не настроено",
  error: "Ошибка",
  checking: "Проверяется",
};

function StateIcon({ state }: { state: IntegrationCheck["state"] }) {
  if (state === "ready") return <CheckCircle2 size={18} className="text-emerald-300" />;
  if (state === "limited") return <CircleAlert size={18} className="text-amber-300" />;
  if (state === "error") return <CircleX size={18} className="text-rose-300" />;
  return <CircleDashed size={18} className="text-slate-400" />;
}

function CheckRow({ check }: { check: IntegrationCheck }) {
  return (
    <div className="rounded-xl border border-white/8 bg-white/[.03] p-3">
      <div className="flex items-start gap-3">
        <StateIcon state={check.state} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="font-medium text-white">{check.name}</span>
            <span className="text-xs text-slate-400">{stateLabel[check.state]}</span>
            {check.active && <span className="text-xs text-violet-300">включено</span>}
          </div>
          <p className="mt-1 text-sm text-slate-300">{check.message}</p>
          {check.detail && <p className="mt-1 break-words text-xs text-slate-500">{check.detail}</p>}
        </div>
      </div>
    </div>
  );
}

function SetupGuide() {
  return (
    <details className="mt-5 rounded-xl border border-white/10 bg-black/20 p-4">
      <summary className="cursor-pointer text-sm font-medium text-white">
        Как работают встроенный анализ и необязательные интеграции
      </summary>
      <div className="mt-4 grid gap-3 lg:grid-cols-2">
        <div className="rounded-xl bg-white/[.04] p-3">
          <h3 className="font-medium text-white">ListenBrainz</h3>
          <p className="mt-1 text-sm text-slate-300">
            Откройте «Настройки → Рекомендации → ListenBrainz, MusicBrainz и AudioMuse». Укажите имя
            профиля и User token, затем нажмите «Сохранить ListenBrainz». Cryon применит подключение
            сразу, перезапуск не нужен.
          </p>
        </div>

        <div className="rounded-xl bg-white/[.04] p-3">
          <h3 className="font-medium text-white">MusicBrainz</h3>
          <p className="mt-1 text-sm text-slate-300">
            Там же включите «Автоматически обогащать метаданные». API-ключ не требуется. Cryon сам
            использует публичный MusicBrainz и показывает результат проверки здесь.
          </p>
        </div>

        <div className="rounded-xl bg-white/[.04] p-3">
          <h3 className="font-medium text-white">Встроенный анализ потоков</h3>
          <p className="mt-1 text-sm text-slate-300">
            Ничего настраивать не нужно. Cryon автоматически собирает короткий фрагмент текущего потока
            через mpv на Windows или Media3 на Android, строит локальные признаки и сохраняет их в SQLite.
            После нескольких секунд воспроизведения статус появится в «Проверить всё».
          </p>
        </div>

        <div className="rounded-xl bg-white/[.04] p-3">
          <h3 className="font-medium text-white">AudioMuse-AI</h3>
          <p className="mt-1 text-sm text-slate-300">
            Это дополнительный внешний runtime с собственной акустической моделью. Базовый анализ и работа
            рекомендаций Cryon от него не зависят. На Windows Cryon может запускать bundled runtime рядом
            с приложением, если нужен именно AudioMuse-AI. На Android используется встроенный анализ без
            отдельного Python-сервера.
          </p>
        </div>

        <div className="rounded-xl bg-white/[.04] p-3">
          <h3 className="font-medium text-white">Другие источники</h3>
          <p className="mt-1 text-sm text-slate-300">
            YouTube Music, SoundCloud, Яндекс Музыка и VK Музыка имеют отдельные настройки в разделе
            «Подключения». Жёлтый статус означает ограниченный режим источника.
          </p>
        </div>
      </div>
      <div className="mt-3 rounded-xl bg-violet-500/[.08] p-3 text-sm text-slate-300">
        <h3 className="font-medium text-white">Как проверить результат</h3>
        <ol className="mt-2 list-decimal space-y-1 pl-5">
          <li>Сохраните интеграцию в разделе «Рекомендации».</li>
          <li>Нажмите «Проверить всё» на этой странице.</li>
          <li>Для MusicBrainz выполните поиск трека и откройте его метаданные.</li>
          <li>Для ListenBrainz обновите подборку рекомендаций и проверьте персональные результаты.</li>
          <li>Для AudioMuse пересоберите Cryon DJ и проверьте акустически похожие результаты.</li>
        </ol>
      </div>
    </details>
  );
}
export function IntegrationDiagnostics() {
  const runtimeAvailable = hasApiV1Runtime();
  const query = useQuery({
    queryKey: ["integrationDiagnostics"],
    queryFn: getIntegrationDiagnostics,
    enabled: runtimeAvailable,
    staleTime: 0,
  });
  const data = query.data;

  return (
    <section className="mb-5 rounded-2xl border border-violet-400/25 bg-violet-500/[.06] p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-white">Проверка интеграций</h2>
          <p className="mt-1 max-w-3xl text-sm text-slate-300">
            Здесь видно, отвечает ли локальный движок и какие внешние сервисы реально доступны.
            «Не настроено» означает, что функция отключена и не требуется для базового проигрывания.
          </p>
        </div>
        <button
          type="button"
          onClick={() => void query.refetch()}
          disabled={query.isFetching || !runtimeAvailable}
          className="inline-flex items-center gap-2 rounded-lg bg-white/10 px-3 py-2 text-sm text-slate-100 hover:bg-white/15 disabled:opacity-50"
        >
          <RefreshCw size={16} className={query.isFetching ? "animate-spin" : undefined} />
          Проверить всё
        </button>
      </div>

      {query.isError && (
        <p role="alert" className="mt-4 rounded-xl bg-rose-500/10 p-3 text-sm text-rose-200">
          Не удалось получить диагностику: {(query.error as Error).message}
        </p>
      )}

      {data && (
        <>
          <div className="mt-4 grid gap-2 lg:grid-cols-2">
            <CheckRow check={data.api} />
            {data.integrations.map((check) => <CheckRow key={check.id} check={check} />)}
          </div>
          <div className="mt-5">
            <h3 className="mb-2 text-sm font-medium text-slate-200">Источники музыки</h3>
            <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {data.sources.map((source) => (
                <div key={source.id} className="rounded-xl border border-white/8 bg-black/20 p-3">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm text-white">{sourceName(source.id as SourceId)}</span>
                    <span className={source.level === "ok" ? "text-xs text-emerald-300" : source.level === "limited" ? "text-xs text-amber-300" : "text-xs text-slate-500"}>
                      {source.level === "ok" ? "Работает" : source.level === "limited" ? "Частично" : "Выключен"}
                    </span>
                  </div>
                  {source.error && <p className="mt-1 text-xs text-rose-300">{source.error}</p>}
                </div>
              ))}
            </div>
          </div>
          <p className="mt-4 text-xs text-slate-500">
            Последняя проверка {new Date(data.checkedAt).toLocaleString("ru-RU")}
          </p>
        </>
      )}

      <SetupGuide />

      {!runtimeAvailable && (
        <p className="mt-4 text-sm text-amber-200">
          Backend недоступен в этом runtime. Откройте приложение Cryon, чтобы получить реальные статусы.
        </p>
      )}

      {runtimeAvailable && !data && !query.isError && (
        <p className="mt-4 text-sm text-slate-400">Получаем состояние сервисов…</p>
      )}
    </section>
  );
}
