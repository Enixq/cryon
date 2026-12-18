import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, Trash2 } from "lucide-react";
import { request } from "../api/v1";
import type { HistoryFilter, ListeningStats } from "../api/listening";
import { plural } from "../lib/format";

type Report = {
  id: string;
  title: string;
  createdAtMs: number;
  filter: HistoryFilter;
  stats: ListeningStats;
};
export function MusicReports({
  filter,
  stats,
  label,
}: {
  filter: HistoryFilter;
  stats: ListeningStats;
  label: string;
}) {
  const qc = useQueryClient();
  const [selected, setSelected] = useState<Report | null>(null);
  const q = useQuery({
    queryKey: ["listeningReports"],
    queryFn: () => request<Report[]>("/v1/listening/reports"),
  });
  const save = useMutation({
    mutationFn: () =>
      request<Report[]>("/v1/listening/reports", {
        method: "POST",
        body: JSON.stringify({
          title: label,
          filter,
          offsetMinutes: -new Date().getTimezoneOffset(),
        }),
      }),
    onSuccess: (data) => qc.setQueryData(["listeningReports"], data),
  });
  const remove = useMutation({
    mutationFn: (id: string) =>
      request<Report[]>(`/v1/listening/reports?id=${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: (data) => qc.setQueryData(["listeningReports"], data),
  });
  const current = selected?.stats ?? stats;
  const download = () => {
    const report = selected ?? { title: label, filter, stats, createdAtMs: Date.now() };
    const url = URL.createObjectURL(
      new Blob([JSON.stringify(report, null, 2)], { type: "application/json" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = "cryon-music-report.json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  return (
    <section className="rounded-2xl border border-violet-300/15 bg-violet-500/5 p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-semibold text-white">Музыкальные итоги</h2>
        <button
          disabled={save.isPending}
          onClick={() => save.mutate()}
          className="rounded-xl bg-violet-500 px-4 py-2 text-sm text-white"
        >
          Сохранить период
        </button>
      </div>
      <p className="mt-2 text-xs text-slate-400">
        Хранятся последние 12 карточек. Сохранённый итог — снимок статистики на момент создания.
      </p>
      <div className="my-4 flex flex-wrap gap-2">
        <button
          onClick={() => setSelected(null)}
          className="rounded-lg bg-white/5 px-3 py-2 text-xs text-violet-200"
        >
          Текущий период
        </button>
        {q.data?.map((r) => (
          <div key={r.id} className="flex items-center rounded-lg bg-white/5">
            <button onClick={() => setSelected(r)} className="px-3 py-2 text-xs text-slate-300">
              {r.title} · {new Date(r.createdAtMs).toLocaleDateString("ru-RU")}
            </button>
            <button
              aria-label={`Удалить итог ${r.title}`}
              onClick={() => {
                if (selected?.id === r.id) setSelected(null);
                remove.mutate(r.id);
              }}
              className="p-2 text-slate-400"
            >
              <Trash2 size={13} />
            </button>
          </div>
        ))}
      </div>
      {(q.isError || save.isError || remove.isError) && (
        <p role="alert" className="my-3 text-sm text-rose-300">
          Не удалось обновить итоги.{" "}
          <button onClick={() => void q.refetch()} className="underline">
            Повторить загрузку
          </button>
        </p>
      )}
      {q.isPending && <p className="text-sm text-slate-400">Загружаем сохранённые итоги…</p>}
      {save.isSuccess && (
        <p role="status" className="mb-3 text-sm text-emerald-300">
          Итог сохранён
        </p>
      )}
      <article className="rounded-2xl bg-gradient-to-br from-violet-600/20 to-sky-600/10 p-5">
        <p className="text-xs uppercase tracking-widest text-violet-200">
          {selected?.title ?? label}
        </p>
        <p className="mt-3 text-4xl font-semibold text-white">
          {Math.floor(current.heardMs / 60000)}{" "}
          <span className="text-sm">
            {plural(Math.floor(current.heardMs / 60000), "минута", "минуты", "минут")} музыки
          </span>
        </p>
        <p className="mt-4 text-sm text-slate-300">
          Исполнитель периода: {current.artistsTop[0]?.name ?? "недостаточно данных"}
        </p>
        <p className="mt-1 text-sm text-slate-300">
          Главный жанр: {current.genresTop[0]?.name ?? "нет метаданных"}
        </p>
        <p className="mt-1 text-sm text-slate-300">
          Открытие: {current.discoveriesTop?.[0]?.name ?? "пока нет"}
        </p>
        <p className="mt-1 text-sm text-slate-300">
          Самый музыкальный день:{" "}
          {[...current.days].sort((a, b) => b.heardMs - a.heardMs)[0]?.label ?? "пока нет"}
        </p>
        <p className="mt-4 text-xs text-slate-400">
          {current.plays} прослушиваний · {current.tracks} композиций · {current.discoveries}{" "}
          открытий
        </p>
        {!window.CryonAndroid && (
          <button
            onClick={download}
            className="mt-4 flex items-center gap-2 text-sm text-violet-200"
          >
            <Download size={15} />
            Скачать данные итога
          </button>
        )}
      </article>
    </section>
  );
}
