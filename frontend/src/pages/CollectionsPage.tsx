import { useEffect, useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Play, Plus, SlidersHorizontal, Trash2, X } from "lucide-react";
import {
  deleteSmartCollection,
  previewSmartCollection,
  saveSmartCollection,
  smartCollections,
  type SmartCollection,
  type SmartRule,
} from "../shared/api/listening";
import { ListeningNavigation } from "../shared/ui/ListeningNavigation";
import { PageHeader } from "../shared/ui/PageHeader";
import { TrackRow } from "../shared/ui/TrackRow";
import { useTrackListPlayer } from "../store/playerStore";
import { onFavoritesChanged, onPlaylistsChanged } from "../shared/api/client";
const empty: SmartCollection = { id: "", title: "", match: "all", rules: [] };
export const templates: { title: string; rules: SmartRule[] }[] = [
  {
    title: "Слушал за последние 30 дней",
    rules: [{ field: "last_played", operator: "within_days", value: "30" }],
  },
  {
    title: "Давно не включал",
    rules: [
      { field: "plays", operator: "gte", value: "1" },
      { field: "last_played", operator: "older_days", value: "90" },
    ],
  },
  { title: "Часто слушаю", rules: [{ field: "plays", operator: "gte", value: "5" }] },
  {
    title: "Новые любимые",
    rules: [
      { field: "favorite", operator: "equals", value: "1" },
      { field: "favorite_at", operator: "within_days", value: "30" },
    ],
  },
  { title: "Часто пропускаю", rules: [{ field: "skips", operator: "gte", value: "3" }] },
  {
    title: "Недавно добавленные",
    rules: [{ field: "added_at", operator: "within_days", value: "30" }],
  },
  {
    title: "Забытые композиции",
    rules: [
      { field: "favorite", operator: "equals", value: "1" },
      { field: "last_played", operator: "older_days", value: "180" },
    ],
  },
  {
    title: "Мои открытия",
    rules: [{ field: "first_played", operator: "within_days", value: "30" }],
  },
  { title: "Редко воспроизводимые", rules: [{ field: "plays", operator: "lte", value: "2" }] },
  {
    title: "Любимые исполнители",
    rules: [{ field: "favorite_artist", operator: "equals", value: "1" }],
  },
];
const fields: Record<string, string> = {
  title: "Название",
  artist: "Исполнитель",
  album: "Альбом",
  genre: "Жанр",
  source: "Источник",
  plays: "Прослушивания",
  skips: "Пропуски",
  duration: "Длительность (сек.)",
  favorite: "Избранное (1 — да, 0 — нет)",
  favorite_artist: "Исполнитель из избранного (1 — да, 0 — нет)",
  added_at: "Дата добавления",
  favorite_at: "Добавлено в избранное",
  last_played: "Последнее прослушивание",
  first_played: "Первое прослушивание",
};
function ops(f: string) {
  return ["title", "artist", "album", "genre", "source"].includes(f)
    ? { contains: "содержит", equals: "совпадает" }
    : ["added_at", "favorite_at", "last_played", "first_played"].includes(f)
      ? { within_days: "за последние дни", older_days: "раньше, чем дней назад" }
      : { equals: "равно", gte: "не меньше", lte: "не больше" };
}
export default function CollectionsPage() {
  const qc = useQueryClient(),
    player = useTrackListPlayer();
  const [draft, setDraft] = useState<SmartCollection | null>(null);
  const [preview, setPreview] = useState<SmartCollection | null>(null);
  const list = useQuery({ queryKey: ["smartCollections"], queryFn: smartCollections });
  useEffect(() => {
    const t = setTimeout(() => setPreview(draft), 300);
    return () => clearTimeout(t);
  }, [draft]);
  const out = useQuery({
    queryKey: ["smartPreview", preview],
    queryFn: ({ signal }) => previewSmartCollection(preview!, signal),
    enabled: Boolean(preview),
  });
  const save = useMutation({
    mutationFn: saveSmartCollection,
    onSuccess: (saved) => {
      setDraft(saved);
      void qc.invalidateQueries({ queryKey: ["smartCollections"] });
    },
  });
  const remove = useMutation({
    mutationFn: deleteSmartCollection,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["smartCollections"] }),
  });
  useEffect(() => {
    let pending: ReturnType<typeof setTimeout> | undefined;
    const f = () => {
      if (pending) return;
      pending = setTimeout(() => {
        pending = undefined;
        void qc.invalidateQueries({ queryKey: ["smartPreview"] });
      }, 10000);
    };
    window.addEventListener("cryon:listening-changed", f);
    const offFavorites = onFavoritesChanged(f);
    const offPlaylists = onPlaylistsChanged(f);
    return () => {
      window.removeEventListener("cryon:listening-changed", f);
      offFavorites();
      offPlaylists();
      if (pending) clearTimeout(pending);
    };
  }, [qc]);
  const input =
    "min-w-0 w-full rounded-xl border border-white/10 bg-[#191a28] px-3 py-2.5 text-sm text-white";
  const change = (i: number, p: Partial<SmartRule>) =>
    setDraft((d) =>
      d ? { ...d, rules: d.rules.map((r, j) => (i === j ? { ...r, ...p } : r)) } : d,
    );
  return (
    <div className="flex flex-col gap-6 py-2">
      <PageHeader
        title="Умные коллекции"
        subtitle="Плейлисты обновляются по сохранённым условиям"
        icon={SlidersHorizontal}
      />
      <ListeningNavigation />
      <section>
        <div className="mb-3 flex justify-between">
          <h2 className="font-semibold text-white">Ваши коллекции</h2>
          <button
            onClick={() => setDraft({ ...empty })}
            className="flex items-center gap-2 rounded-xl bg-violet-500 px-4 py-2 text-sm text-white"
          >
            <Plus size={16} />
            Создать
          </button>
        </div>
        {list.isError && (
          <p role="alert" className="text-rose-300">
            Не удалось загрузить коллекции.{" "}
            <button className="underline" onClick={() => void list.refetch()}>
              Повторить
            </button>
          </p>
        )}
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {list.data?.map((d) => (
            <article key={d.id} className="rounded-2xl border border-white/10 p-4">
              <button onClick={() => setDraft(d)} className="w-full text-left">
                <SlidersHorizontal className="mb-4 text-violet-300" />
                <h3 className="font-semibold text-white">{d.title}</h3>
                <p className="mt-1 text-xs text-slate-500">{d.rules.length} условий</p>
              </button>
              <button
                aria-label={`Удалить ${d.title}`}
                onClick={() => remove.mutate(d.id)}
                className="mt-3 text-slate-500 hover:text-rose-300"
              >
                <Trash2 size={15} />
              </button>
            </article>
          ))}
        </div>
        {list.isPending && (
          <p role="status" className="text-sm text-slate-400">
            Загрузка коллекций…
          </p>
        )}
        {remove.isError && (
          <p role="alert" className="text-rose-300">
            Не удалось удалить коллекцию.
          </p>
        )}
        {list.isSuccess && !list.data.length && (
          <p className="mt-3 rounded-xl border border-dashed border-white/10 p-5 text-sm text-slate-500">
            Коллекций пока нет.
          </p>
        )}
      </section>
      {draft && (
        <section className="rounded-2xl border border-violet-400/25 p-5">
          <div className="mb-5 flex justify-between">
            <h2 className="font-semibold text-white">Настройка коллекции</h2>
            <button onClick={() => setDraft(null)}>
              <X size={18} />
            </button>
          </div>
          <input
            aria-label="Название коллекции"
            className={`${input} w-full`}
            value={draft.title}
            onChange={(e) => setDraft({ ...draft, title: e.target.value })}
            placeholder="Название"
          />
          <div className="my-4 flex gap-2">
            {(["all", "any"] as const).map((m) => (
              <button
                key={m}
                onClick={() => setDraft({ ...draft, match: m })}
                className={`rounded-lg px-3 py-2 text-sm ${draft.match === m ? "bg-violet-500 text-white" : "bg-white/5 text-slate-400"}`}
              >
                {m === "all" ? "Все условия" : "Любое условие"}
              </button>
            ))}
          </div>
          {draft.rules.map((r, i) => (
            <div key={i} className="mb-2 grid gap-2 sm:grid-cols-4">
              <select
                aria-label={`Поле ${i + 1}`}
                className={input}
                value={r.field}
                onChange={(e) =>
                  change(i, {
                    field: e.target.value,
                    operator: Object.keys(ops(e.target.value))[0],
                  })
                }
              >
                {Object.entries(fields).map(([v, l]) => (
                  <option key={v} value={v}>
                    {l}
                  </option>
                ))}
              </select>
              <select
                aria-label={`Условие ${i + 1}`}
                className={input}
                value={r.operator}
                onChange={(e) => change(i, { operator: e.target.value })}
              >
                {Object.entries(ops(r.field)).map(([v, l]) => (
                  <option key={v} value={v}>
                    {l}
                  </option>
                ))}
              </select>
              <input
                aria-label={`Значение ${i + 1}`}
                className={input}
                value={r.value}
                onChange={(e) => change(i, { value: e.target.value })}
                placeholder="Значение"
              />
              <button
                aria-label={`Убрать условие ${i + 1}`}
                onClick={() => setDraft({ ...draft, rules: draft.rules.filter((_, j) => j !== i) })}
                className="text-slate-500 hover:text-rose-300"
              >
                <X size={16} />
              </button>
            </div>
          ))}
          <button
            disabled={draft.rules.length >= 20}
            onClick={() =>
              setDraft({
                ...draft,
                rules: [...draft.rules, { field: "artist", operator: "contains", value: "" }],
              })
            }
            className="text-sm text-violet-300"
          >
            + Добавить условие
          </button>
          <div className="mt-5 grid gap-5 lg:grid-cols-2">
            <div>
              <p className="text-xs uppercase tracking-widest text-slate-500">Предпросмотр</p>
              {out.isPending ? (
                <p className="mt-3 text-sm text-slate-400">Проверяем…</p>
              ) : out.isError ? (
                <p role="alert" className="mt-3 text-sm text-rose-300">
                  {out.error.message}
                </p>
              ) : (
                <>
                  <p className="mt-3 text-3xl text-white">
                    {out.data?.count ?? 0} <span className="text-sm text-slate-400">треков</span>
                  </p>
                  {Boolean(out.data?.tracks.length) && (
                    <button
                      className="my-3 flex items-center gap-2 text-sm text-violet-300"
                      onClick={() => player.playTrack(out.data!.tracks[0], out.data!.tracks)}
                    >
                      <Play size={16} />
                      Слушать коллекцию
                    </button>
                  )}
                  {(out.data?.count ?? 0) > 500 && (
                    <p className="text-xs text-slate-400">
                      Для воспроизведения загружены первые 500 треков.
                    </p>
                  )}
                  {(out.data?.tracks ?? []).slice(0, 8).map((t) => (
                    <TrackRow
                      key={t.id}
                      track={t}
                      active={player.activeTrackId === t.id}
                      playing={player.isPlaying}
                      onPlay={(t) => player.playTrack(t, out.data?.tracks ?? [])}
                    />
                  ))}
                </>
              )}
            </div>
            <div className="flex items-end gap-2">
              <button
                onClick={() => save.mutate(draft)}
                disabled={
                  !draft.title.trim() ||
                  out.isError ||
                  out.isPending ||
                  preview !== draft ||
                  save.isPending
                }
                className="rounded-xl bg-violet-500 px-5 py-3 text-sm text-white"
              >
                Сохранить условия
              </button>
              {save.isSuccess && JSON.stringify(save.data) === JSON.stringify(draft) && (
                <span className="text-sm text-emerald-300">Сохранено</span>
              )}
              {save.isError && (
                <span role="alert" className="text-sm text-rose-300">
                  {save.error.message}
                </span>
              )}
            </div>
          </div>
        </section>
      )}
      {!draft && (
        <section>
          <h2 className="mb-3 font-semibold text-white">Готовые шаблоны</h2>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {templates.map(({ title, rules }) => (
              <button
                key={title}
                onClick={() =>
                  setDraft({
                    ...empty,
                    title,
                    rules: rules.map((r) => ({ ...r })),
                  })
                }
                className="rounded-xl border border-white/10 p-4 text-left text-sm text-slate-300 hover:border-violet-400/40"
              >
                {title}
              </button>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
