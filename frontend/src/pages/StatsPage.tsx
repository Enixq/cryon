import { useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Clock3, Headphones, Music2, Play, Sparkles } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { listeningStats, type HistoryFilter, type StatPoint } from "../shared/api/listening";
import { MusicReports } from "../shared/ui/MusicReports";
import { ListeningNavigation } from "../shared/ui/ListeningNavigation";
import { PageHeader } from "../shared/ui/PageHeader";
import { useTrackListPlayer } from "../store/playerStore";
export function periodFilter(period: string, now = new Date()): HistoryFilter {
  const end = new Date(now);
  end.setHours(24, 0, 0, 0);
  if (period === "all") return { toMs: end.getTime() };
  const from = new Date(end);
  if (period === "year") {
    from.setFullYear(now.getFullYear(), 0, 1);
    from.setHours(0, 0, 0, 0);
  } else from.setDate(from.getDate() - Number(period));
  return { fromMs: from.getTime(), toMs: end.getTime() };
}
export function group(points: StatPoint[], kind: string) {
  const m = new Map<string, StatPoint>();
  for (const p of points) {
    let l = p.label;
    if (kind === "month") l = l.slice(0, 7);
    if (kind === "week") {
      const d = new Date(`${l}T12:00:00`);
      d.setDate(d.getDate() - ((d.getDay() + 6) % 7));
      l = localDate(d);
    }
    const x = m.get(l) ?? { label: l, heardMs: 0, plays: 0 };
    x.heardMs += p.heardMs;
    x.plays += p.plays;
    m.set(l, x);
  }
  return [...m.values()];
}
export function localDate(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
function Bars({ points, onOpen }: { points: StatPoint[]; onOpen?: (label: string) => void }) {
  const max = Math.max(1, ...points.map((p) => p.heardMs));
  return (
    <div className="flex h-40 items-end gap-1 overflow-x-auto border-b border-white/10 pb-1">
      {points.map((p) => (
        <button
          key={p.label}
          title={`${p.label}: ${Math.round(p.heardMs / 60000)} мин`}
          aria-label={`${p.label}: ${Math.round(p.heardMs / 60000)} мин`}
          onClick={() => onOpen?.(p.label)}
          disabled={!onOpen}
          className="min-w-2 flex-1 rounded-t bg-violet-400/70"
          style={{ height: `${Math.max(p.heardMs ? 3 : 0, (p.heardMs / max) * 100)}%` }}
        />
      ))}
    </div>
  );
}
const time = (ms: number) =>
  ms >= 3600000 ? `${(ms / 3600000).toFixed(1)} ч` : `${Math.floor(ms / 60000)} мин`;
export default function StatsPage() {
  const [period, setPeriod] = useState("30"),
    [bucket, setBucket] = useState("day"),
    [rank, setRank] = useState("tracksTop");
  const [from, setFrom] = useState(localDate(new Date(Date.now() - 29 * 86400000)));
  const [until, setUntil] = useState(localDate(new Date()));
  const filter = useMemo(() => {
    if (period !== "custom") return periodFilter(period);
    const end = new Date(`${until}T00:00:00`);
    end.setDate(end.getDate() + 1);
    return { fromMs: new Date(`${from}T00:00:00`).getTime(), toMs: end.getTime() };
  }, [period, from, until]);
  const valid =
    Number.isFinite(filter.toMs) &&
    (filter.fromMs === undefined ||
      (Number.isFinite(filter.fromMs) && filter.fromMs < filter.toMs!));
  const q = useQuery({
    queryKey: ["listeningStats", filter],
    queryFn: ({ signal }) => listeningStats(filter, signal),
    enabled: valid,
  });
  const qc = useQueryClient();
  const nav = useNavigate();
  const player = useTrackListPlayer();
  useEffect(() => {
    const f = () => qc.invalidateQueries({ queryKey: ["listeningStats"], refetchType: "none" });
    window.addEventListener("cryon:listening-changed", f);
    return () => window.removeEventListener("cryon:listening-changed", f);
  }, [qc]);
  const s = q.data;
  const ranks = !s
    ? []
    : rank === "repeats"
      ? s.tracksTop.filter((r) => r.plays > 1)
      : rank === "lowSkips"
        ? s.tracksTop
            .filter((r) => r.plays >= 3)
            .sort((a, b) => a.skips / (a.plays + a.skips) - b.skips / (b.plays + b.skips))
        : (s[
            rank as
              | "tracksTop"
              | "artistsTop"
              | "albumsTop"
              | "genresTop"
              | "discoveriesTop"
              | "newArtistsTop"
          ] ?? []);
  const previousFilter = filter.fromMs
    ? { fromMs: filter.fromMs - (filter.toMs! - filter.fromMs), toMs: filter.fromMs }
    : null;
  const previous = useQuery({
    queryKey: ["listeningStats", previousFilter],
    queryFn: ({ signal }) => listeningStats(previousFilter!, signal),
    enabled: valid && Boolean(previousFilter),
  });
  const hours = Array.from(
    { length: 24 },
    (_, h) =>
      s?.hours.find((p) => Number(p.label) === h) ?? {
        label: String(h).padStart(2, "0"),
        heardMs: 0,
        plays: 0,
      },
  );
  const maxDay = Math.max(1, ...(s?.days.map((d) => d.heardMs) ?? []));
  return (
    <div className="flex flex-col gap-6 py-2">
      <PageHeader
        title="Cryon Stats"
        subtitle="История, привычки и музыкальный портрет"
        icon={Activity}
      />
      <ListeningNavigation />
      <div className="flex flex-wrap gap-2">
        {[
          ["7", "7 дней"],
          ["30", "30 дней"],
          ["90", "90 дней"],
          ["year", "Этот год"],
          ["all", "Всё время"],
          ["custom", "Свои даты"],
        ].map(([id, label]) => (
          <button
            key={id}
            onClick={() => setPeriod(id)}
            className={`rounded-full px-4 py-2 text-sm ${period === id ? "bg-violet-500 text-white" : "bg-white/5 text-slate-400"}`}
          >
            {label}
          </button>
        ))}
      </div>
      <button
        onClick={() => void q.refetch()}
        disabled={q.isFetching}
        className="self-start rounded-full bg-white/5 px-4 py-2 text-sm text-slate-400"
      >
        Обновить
      </button>
      {period === "custom" && (
        <div className="flex flex-wrap items-center gap-3 text-sm text-slate-400">
          <label>
            С{" "}
            <input
              aria-label="Начало периода"
              type="date"
              value={from}
              onChange={(e) => setFrom(e.target.value)}
              className="rounded-lg bg-white/5 p-2"
            />
          </label>
          <label>
            По{" "}
            <input
              aria-label="Конец периода"
              type="date"
              value={until}
              onChange={(e) => setUntil(e.target.value)}
              className="rounded-lg bg-white/5 p-2"
            />
          </label>
          {!valid && <p role="alert">Выберите корректный диапазон.</p>}
        </div>
      )}
      {q.isPending && valid && (
        <p role="status" className="text-slate-400">
          Собираем историю…
        </p>
      )}
      {q.isError && (
        <p role="alert" className="text-rose-300">
          Не удалось загрузить статистику.{" "}
          <button className="underline" onClick={() => void q.refetch()}>
            Повторить
          </button>
        </p>
      )}
      {s && (
        <>
          <section className="rounded-3xl border border-violet-300/15 bg-gradient-to-br from-violet-500/20 to-[#10131d] p-6">
            <p className="text-xs uppercase tracking-widest text-violet-300">Музыкальный пульс</p>
            <h2 className="mt-3 text-5xl font-semibold text-white">{time(s.heardMs)}</h2>
            <p className="mt-2 text-sm text-slate-400">Фактически услышанное время</p>
            <div className="mt-6 grid grid-cols-2 gap-4 border-t border-white/10 pt-5 sm:grid-cols-4">
              {[
                ["Прослушиваний", s.plays],
                ["Композиции", s.tracks],
                ["Исполнители", s.artists],
                ["Альбомы", s.albums],
              ].map(([l, n]) => (
                <div key={String(l)}>
                  <b className="text-2xl text-white">{String(n)}</b>
                  <p className="text-xs text-slate-400">{String(l)}</p>
                </div>
              ))}
            </div>
          </section>
          {s.plays === 0 && (
            <section className="rounded-2xl border border-white/10 p-5 text-slate-400">
              <Headphones className="mb-3 text-violet-300" />
              <p className="text-white">История пока пуста</p>
              <p className="mt-1 text-sm">
                Полное прослушивание засчитывается после 30 секунд, для трека короче минуты — после
                половины длительности.
              </p>
            </section>
          )}
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {[
              [Sparkles, "Открытия", s.discoveries],
              [Music2, "На повторе", s.repeated],
              [Clock3, "Пропуски", s.skips],
              [Activity, "Новые исполнители", s.newArtists],
            ].map(([I, l, n]) => {
              const Icon = I as typeof Activity;
              return (
                <div
                  key={String(l)}
                  className="rounded-2xl border border-white/10 bg-white/[0.025] p-4"
                >
                  <Icon size={18} className="mb-3 text-violet-300" />
                  <b className="text-2xl text-white">{String(n)}</b>
                  <p className="text-xs text-slate-400">{String(l)}</p>
                </div>
              );
            })}
          </div>
          <div className="grid gap-4 lg:grid-cols-2">
            <section className="rounded-2xl border border-white/10 p-5">
              <div className="mb-5 flex justify-between">
                <h2 className="font-semibold text-white">Активность</h2>
                <select
                  aria-label="Группировка активности"
                  value={bucket}
                  onChange={(e) => setBucket(e.target.value)}
                  className="rounded-lg bg-white/5 p-2 text-xs text-slate-300"
                >
                  <option value="day">Дни</option>
                  <option value="week">Недели</option>
                  <option value="month">Месяцы</option>
                </select>
              </div>
              {s.days.length ? (
                <Bars
                  points={group(s.days, bucket)}
                  onOpen={bucket === "day" ? (date) => nav(`/history?date=${date}`) : undefined}
                />
              ) : (
                <p className="text-sm text-slate-500">Нет активности</p>
              )}
              <p className="mt-3 text-xs text-slate-500">
                Данные считаются из фактического времени прослушивания.
              </p>
            </section>
            <section className="rounded-2xl border border-white/10 p-5">
              <h2 className="mb-5 font-semibold text-white">Ритм дня</h2>
              <Bars points={hours} />
              <div className="mt-2 flex justify-between text-xs text-slate-500">
                <span>00:00</span>
                <span>12:00</span>
                <span>23:00</span>
              </div>
            </section>
          </div>
          {s.days.length > 0 && (
            <section className="rounded-2xl border border-white/10 p-5">
              <h2 className="mb-4 font-semibold text-white">Календарь прослушиваний</h2>
              <div className="flex max-h-48 flex-wrap gap-1.5 overflow-y-auto">
                {s.days.map((d) => (
                  <button
                    key={d.label}
                    title={`${d.label}: ${time(d.heardMs)}`}
                    aria-label={`История ${d.label}`}
                    onClick={() => nav(`/history?date=${d.label}`)}
                    className="rounded-lg border border-violet-300/10 px-2 py-2 text-xs text-white"
                    style={{
                      backgroundColor: `rgba(139,92,246,${0.12 + (0.7 * d.heardMs) / maxDay})`,
                    }}
                  >
                    {d.label.slice(5)}
                  </button>
                ))}
              </div>
              <p className="mt-3 text-xs text-slate-500">
                Нажмите на день, чтобы открыть хронику. Время сессии относится ко дню её начала.
              </p>
            </section>
          )}
          <section className="rounded-2xl border border-white/10 p-5">
            <div className="mb-4 flex flex-wrap gap-2">
              {[
                ["tracksTop", "Треки"],
                ["artistsTop", "Исполнители"],
                ["albumsTop", "Альбомы"],
                ["genresTop", "Жанры"],
                ["repeats", "На повторе"],
                ["lowSkips", "Редко пропускаю"],
                ["newArtistsTop", "Новые исполнители"],
                ["discoveriesTop", "Открытия"],
              ].map(([id, label]) => (
                <button
                  key={id}
                  onClick={() => setRank(id as typeof rank)}
                  className={`rounded-lg px-3 py-2 text-xs ${rank === id ? "bg-violet-400/20 text-violet-200" : "bg-white/5 text-slate-400"}`}
                >
                  {label}
                </button>
              ))}
            </div>
            {ranks.length ? (
              ranks.slice(0, 100).map((r, i) => (
                <button
                  key={`${r.name}-${i}`}
                  onClick={() =>
                    rank === "artistsTop" || rank === "newArtistsTop"
                      ? nav(`/artist/${encodeURIComponent(r.name)}`)
                      : rank === "genresTop"
                        ? nav(`/search?q=${encodeURIComponent(r.name)}`)
                        : player.playTrack(
                            r.track,
                            ranks.map((x) => x.track),
                          )
                  }
                  className="group flex w-full items-center gap-3 rounded-xl px-3 py-3 text-left hover:bg-white/5"
                >
                  <span className="w-5 text-xs text-slate-500">{i + 1}</span>
                  <span className="min-w-0 flex-1 truncate text-sm text-white">{r.name}</span>
                  <span className="text-xs text-slate-400">
                    {r.plays} · {time(r.heardMs)}
                  </span>
                  <Play size={14} className="text-violet-300 opacity-0 group-hover:opacity-100" />
                </button>
              ))
            ) : (
              <p className="text-sm text-slate-500">Недостаточно данных для рейтинга.</p>
            )}
          </section>
          <section className="rounded-2xl border border-white/10 p-5">
            <h2 className="font-semibold text-white">Музыкальный портрет</h2>
            <p className="mt-2 text-sm text-slate-400">
              {s.plays < 10
                ? "Нужно ещё несколько засчитанных прослушиваний, чтобы описание было достоверным."
                : `Главный исполнитель периода: ${s.artistsTop[0]?.name ?? "пока не определён"}. ${s.genresTop[0] ? `Ведущий жанр: ${s.genresTop[0].name}.` : "Жанровые метаданные ещё не накоплены."}`}
            </p>
            {s.plays >= 10 && previous.data && previous.data.plays >= 10 && (
              <div className="mt-4 space-y-2 text-sm text-slate-400">
                <p className="text-white">По сравнению с предыдущим равным периодом</p>
                <p>
                  Время: {time(s.heardMs)} / {time(previous.data.heardMs)} · открытий:{" "}
                  {s.discoveries} / {previous.data.discoveries}.
                </p>
                {s.genresTop.slice(0, 3).map((g) => {
                  const old = previous.data!.genresTop.find((x) => x.name === g.name);
                  return (
                    <p key={g.name}>
                      {g.name}: {g.plays} прослушиваний, ранее {old?.plays ?? 0}.
                    </p>
                  );
                })}
                <p className="text-xs text-slate-500">
                  Жанровые выводы зависят от полноты метаданных. Рейтинг без пропусков требует хотя
                  бы 3 прослушивания.
                </p>
              </div>
            )}
          </section>
          {s.legacy > 0 && (
            <p className="text-xs text-slate-500">
              Сохранено старых записей: {s.legacy}. Их длительность не измерялась и не включается в
              точное время.
            </p>
          )}
          <MusicReports
            filter={filter}
            stats={s}
            label={
              period === "custom"
                ? `${from} — ${until}`
                : period === "all"
                  ? "Всё время"
                  : period === "year"
                    ? "Этот год"
                    : `Последние ${period} дней`
            }
          />
        </>
      )}
    </div>
  );
}
