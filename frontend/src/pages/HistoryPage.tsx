import { Clock3, Trash2 } from "lucide-react";
import { useInfiniteQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useTrackListPlayer } from "../store/playerStore";
import { clearHistory, onHistoryChanged } from "../shared/api/client";
import { listeningHistory, type ListeningRow } from "../shared/api/listening";
import { TrackRow } from "../shared/ui/TrackRow";
import { PageHeader } from "../shared/ui/PageHeader";
import { ListeningNavigation } from "../shared/ui/ListeningNavigation";

export function HistoryPage() {
  const player = useTrackListPlayer(),
    qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  const [search, setSearch] = useState(""),
    [artist, setArtist] = useState(""),
    [album, setAlbum] = useState(""),
    [source, setSource] = useState("");
  const [debounced, setDebounced] = useState({ search, artist, album });
  const date = params.get("date") || "";
  useEffect(() => {
    const timer = setTimeout(() => setDebounced({ search, artist, album }), 250);
    return () => clearTimeout(timer);
  }, [search, artist, album]);
  const start = date ? new Date(`${date}T00:00:00`) : undefined;
  const end = start ? new Date(start) : undefined;
  end?.setDate(end.getDate() + 1);
  const filter = { ...debounced, source, fromMs: start?.getTime(), toMs: end?.getTime() };
  const query = useInfiniteQuery({
    queryKey: ["listeningHistory", filter],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      listeningHistory({ ...filter, beforeId: pageParam }, signal),
    getNextPageParam: (last) => (last.length === 100 ? last[last.length - 1]?.rowId : undefined),
    refetchOnMount: "always",
  });
  useEffect(() => {
    const refresh = () => {
      void qc.invalidateQueries({ queryKey: ["listeningHistory"], refetchType: "none" });
    };
    const off = onHistoryChanged(refresh);
    window.addEventListener("cryon:listening-changed", refresh);
    return () => {
      off();
      window.removeEventListener("cryon:listening-changed", refresh);
    };
  }, [qc]);
  const clear = useMutation({
    mutationFn: clearHistory,
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["listeningHistory"] });
      qc.invalidateQueries({ queryKey: ["listeningStats"] });
    },
  });
  const entries = query.data?.pages.flat() ?? [];
  const groups = new Map<string, ListeningRow[]>();
  for (const e of entries) {
    const d = new Date(e.playedAtMs);
    const label = d.toLocaleDateString("ru-RU", { day: "numeric", month: "long", year: "numeric" });
    groups.set(label, [...(groups.get(label) ?? []), e]);
  }
  const input =
    "min-w-0 rounded-xl border border-white/10 bg-white/5 px-3 py-2.5 text-sm text-white placeholder:text-slate-500";
  return (
    <div className="flex flex-col gap-6 py-2">
      <PageHeader title="История" subtitle="Музыкальная хроника по дням" icon={Clock3} />
      <ListeningNavigation />
      <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-5">
        <input
          aria-label="Поиск в истории"
          className={input}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Поиск по истории"
        />
        <input
          aria-label="Исполнитель"
          className={input}
          value={artist}
          onChange={(e) => setArtist(e.target.value)}
          placeholder="Исполнитель"
        />
        <input
          aria-label="Альбом"
          className={input}
          value={album}
          onChange={(e) => setAlbum(e.target.value)}
          placeholder="Альбом"
        />
        <select
          aria-label="Источник"
          className={input}
          value={source}
          onChange={(e) => setSource(e.target.value)}
        >
          <option className="bg-[#171822]" value="">
            Все источники
          </option>
          {["local", "youtube", "soundcloud", "yandex", "spotify", "vk"].map((id) => (
            <option className="bg-[#171822]" key={id} value={id}>
              {id === "local" ? "Локальная музыка" : id}
            </option>
          ))}
        </select>
        <input
          aria-label="Дата прослушивания"
          className={input}
          type="date"
          value={date}
          onChange={(e) => setParams(e.target.value ? { date: e.target.value } : {})}
        />
      </div>
      <div className="flex flex-wrap items-center gap-4 text-sm text-slate-400">
        <button
          onClick={() => {
            setSearch("");
            setArtist("");
            setAlbum("");
            setSource("");
            setParams({});
          }}
        >
          Сбросить фильтры
        </button>
        <button onClick={() => void query.refetch()}>Обновить</button>
        <button
          onClick={() => clear.mutate()}
          disabled={clear.isPending}
          className="ml-auto flex items-center gap-2 text-slate-500 hover:text-rose-300"
        >
          <Trash2 size={14} />
          Очистить всю историю
        </button>
      </div>
      {query.isPending && (
        <p role="status" className="text-slate-400">
          Загружаем историю…
        </p>
      )}
      {(query.isError || clear.isError) && (
        <p role="alert" className="text-rose-300">
          Не удалось обновить историю.{" "}
          <button onClick={() => void query.refetch()} className="underline">
            Повторить
          </button>
        </p>
      )}
      {!query.isPending && !query.isError && !entries.length && (
        <div className="rounded-2xl border border-white/10 py-16 text-center text-slate-400">
          <Clock3 size={36} className="mx-auto mb-4 text-violet-300/50" />
          <p>В этом периоде нет прослушиваний</p>
          <p className="mt-2 text-sm text-slate-500">
            Попробуйте другую дату или послушайте музыку.
          </p>
        </div>
      )}
      {[...groups].map(([label, rows]) => (
        <section key={label}>
          <h2 className="mb-3 font-semibold text-slate-300">{label}</h2>
          {rows.map((e) => (
            <div key={e.rowId} className="flex items-center gap-2">
              <div className="min-w-0 flex-1">
                <TrackRow
                  track={e.track}
                  active={player.activeTrackId === e.track.id}
                  playing={player.isPlaying}
                  onPlay={(t) =>
                    player.playTrack(
                      t,
                      entries.map((r) => r.track),
                    )
                  }
                  showAlbum
                />
              </div>
              <div className="shrink-0 text-right text-[11px] text-slate-500">
                <p>
                  {new Date(e.playedAtMs).toLocaleTimeString("ru-RU", {
                    hour: "2-digit",
                    minute: "2-digit",
                  })}
                </p>
                <p className={e.qualified ? "text-violet-300" : ""}>
                  {e.state === "legacy"
                    ? "Старый запуск"
                    : `${Math.floor(e.heardMs / 60000)}:${String(Math.floor(e.heardMs / 1000) % 60).padStart(2, "0")} · ${e.state === "skipped" ? "пропуск" : e.qualified ? "засчитано" : "не засчитано"}`}
                </p>
              </div>
            </div>
          ))}
        </section>
      ))}
      {query.hasNextPage && (
        <button
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          className="mx-auto rounded-xl border border-white/10 px-6 py-3 text-sm text-slate-300"
        >
          {query.isFetchingNextPage ? "Загружаем…" : "Более ранние прослушивания"}
        </button>
      )}
    </div>
  );
}
