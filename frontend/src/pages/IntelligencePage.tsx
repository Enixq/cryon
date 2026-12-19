import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Radio, RefreshCw, Sparkles, X } from "lucide-react";
import type { Track } from "../shared/types";
import { getIntelligenceFlow, updateIntelligenceFlow, type IntelligenceFlowKind, type IntelligenceFlowMode, type IntelligenceFlowResponse } from "../shared/api/intelligence";
import { createPlaylist, addTrackToPlaylist, listFavorites, listPlaylists } from "../shared/api/client";
import { usePlayerStore } from "../store/playerStore";
import { TrackRow } from "../shared/ui/TrackRow";
import { useRecoFeedback } from "../shared/lib/useRecoFeedback";
import { notify } from "../store/notificationStore";

const modes: { id: IntelligenceFlowMode; title: string; text: string }[] = [
  { id: "safe", title: "Безопасный выбор", text: "Любимые направления, знакомые исполнители и близкие открытия." },
  { id: "boundaries", title: "Новые границы", text: "Новые записи, смежные жанры и связанные с вашим вкусом исполнители." },
  { id: "experiment", title: "Эксперимент", text: "Больше разнообразия и незнакомых исполнителей по музыкальным связям." },
];
const button = "rounded-xl border border-white/10 bg-white/5 px-4 py-2.5 text-sm text-white transition hover:bg-white/10 disabled:opacity-40";
const input = "rounded-xl border border-white/10 bg-[#161827] px-3 py-2.5 text-sm text-white";

export default function IntelligencePage() {
  const [params] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const navigationSeed = (location.state as { seed?: Track } | null)?.seed;
  const [mode, setMode] = useState<IntelligenceFlowMode>("boundaries");
  const [antiRepeat, setAntiRepeat] = useState<"gentle" | "normal" | "strict">("normal");
  const [kind, setKind] = useState<IntelligenceFlowKind>((params.get("kind") as IntelligenceFlowKind) || "surprise");
  const [label, setLabel] = useState(params.get("label") || "");
  const [seedId, setSeedId] = useState(navigationSeed?.id || "");
  const [playlistId, setPlaylistId] = useState(params.get("playlistId") || "");
  const [result, setResult] = useState<IntelligenceFlowResponse>({ sessionId: "", tracks: [] });
  const [ready, setReady] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [restored, setRestored] = useState(false);
  const [ended, setEnded] = useState(false);
  const [online, setOnline] = useState(navigator.onLine);
  const mounted = useRef(true);
  const feedback = useRecoFeedback();
  const queue = usePlayerStore((s) => s.queue);
  const currentIndex = usePlayerStore((s) => s.currentIndex);
  const isPlaying = usePlayerStore((s) => s.isPlaying);
  const { data: favorites = [] } = useQuery({ queryKey: ["favorites"], queryFn: listFavorites });
  const { data: playlists = [] } = useQuery({ queryKey: ["playlists"], queryFn: listPlaylists });
  const seedTracks = [...new Map([...(navigationSeed ? [navigationSeed] : []), ...queue.slice(currentIndex), ...favorites].map((t) => [t.id, t])).values()];
  const selectedSeed = seedTracks.find((t) => t.id === seedId) || seedTracks[0];
  const tracks = result.tracks;

  useEffect(() => {
    mounted.current = true;
    const updateOnline = () => setOnline(navigator.onLine);
    window.addEventListener("online", updateOnline); window.addEventListener("offline", updateOnline);
    void getIntelligenceFlow().then((value) => {
      if (!mounted.current) return;
      setResult(value);
      if (value.flow) {
        setMode(value.flow.mode); setAntiRepeat(value.flow.antiRepeat); setRestored(true);
        if (!params.has("kind")) { setKind(value.flow.kind); setLabel(value.flow.label); }
      }
    }).catch((e) => { if (mounted.current) setError(e instanceof Error ? e.message : "Не удалось восстановить сессию"); }).finally(() => { if (mounted.current) setReady(true); });
    return () => { mounted.current = false; window.removeEventListener("online", updateOnline); window.removeEventListener("offline", updateOnline); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function run(action: "new" | "next" | "exclude-track" | "exclude-artist" | "settings" | "stop", extra: Partial<Parameters<typeof updateIntelligenceFlow>[0]> = {}) {
    if (loading) return;
    setLoading(true); setError("");
    try {
      if (action === "new" && (kind === "track" || kind === "album") && !selectedSeed) throw new Error("Добавьте трек в очередь или избранное, чтобы выбрать контекст.");
      if (action === "new" && kind === "album" && !selectedSeed?.album) throw new Error("У выбранного трека не указан альбом.");
      const value = await updateIntelligenceFlow({ action, sessionId: result.sessionId, mode, kind, label, antiRepeat, limit: 24,
        ...(action === "new" ? { artist: label, genre: kind === "genre" ? label : undefined, playlistId,
          seed: kind === "track" || kind === "album" ? selectedSeed : undefined } : {}), ...extra });
      if (!mounted.current) return;
      setResult(value); setRestored(false); setEnded(action === "stop");
      const player = usePlayerStore.getState();
      if ((action === "stop" || action === "new") && player.flowSessionId) usePlayerStore.setState({ flowSessionId: "", radio: false, radioWaiting: false });
      if (action === "exclude-track" || action === "exclude-artist") {
        const excluded = extra.track;
        const kept = player.queue.filter((t, i) => i <= player.currentIndex || (action === "exclude-artist" ? !(t.artists || [t.artist]).some((a) => a.toLocaleLowerCase() === extra.artist?.toLocaleLowerCase()) : t.id !== excluded?.id));
        usePlayerStore.setState({ queue: kept });
      }
      return value;
    } catch (e) { if (mounted.current) setError(e instanceof Error ? e.message : "Не удалось получить подборку"); }
    finally { if (mounted.current) setLoading(false); }
  }
  function play(track = tracks[0]) {
    if (!track) return;
    const player = usePlayerStore.getState();
    if (player.currentTrack()?.id === track.id && player.flowSessionId === result.sessionId) player.togglePlay();
    else player.playTrack(track, tracks);
  }
  async function savePlaylist() {
    setSaving(true);
    try {
      const playlist = await createPlaylist(`Удиви меня · ${modes.find((m) => m.id === mode)?.title}`, "Подборка Cryon Intelligence");
      if (!playlist) throw new Error("Плейлист не создан");
      for (const track of tracks) await addTrackToPlaylist(playlist.id, track);
      notify({ kind: "success", title: "Подборка сохранена", message: playlist.title });
    } catch (e) { setError(e instanceof Error ? e.message : "Не удалось сохранить подборку"); }
    finally { setSaving(false); }
  }
  return <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 py-2">
    <header><div className="flex items-center gap-2 text-violet-300"><Sparkles size={20} /><span className="text-xs font-semibold uppercase tracking-[.22em]">Cryon Intelligence</span></div><h1 className="mt-2 text-3xl font-semibold text-white">Удиви меня</h1><p className="mt-2 max-w-2xl text-slate-400">Открывайте музыку по вашему вкусу. Реальные композиции, новые связи и радио, которое продолжает выбранное направление.</p></header>
    {restored && <div role="status" className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-violet-400/20 bg-violet-500/10 p-4 text-sm text-violet-200"><span>Предыдущая сессия восстановлена · {result.flow?.issued.length || 0} предложенных композиций{result.flow?.label ? ` · ${result.flow.label}` : ""}</span><button className={button} disabled={!tracks.length} onClick={() => play()}>Продолжить сессию</button></div>}
    <section aria-label="Степень неожиданности" className="grid gap-3 md:grid-cols-3">{modes.map((item) => <button key={item.id} aria-pressed={mode === item.id} onClick={() => setMode(item.id)} className={`rounded-2xl border p-5 text-left transition ${mode === item.id ? "border-violet-400 bg-violet-500/15" : "border-white/10 bg-white/[.03] hover:bg-white/[.06]"}`}><div className="flex items-center justify-between"><h2 className="font-semibold text-white">{item.title}</h2>{mode === item.id && <ArrowRight size={16} className="text-violet-300" />}</div><p className="mt-2 text-sm leading-relaxed text-slate-400">{item.text}</p></button>)}</section>
    <section className="flex flex-wrap items-end gap-3 rounded-2xl border border-white/10 bg-white/[.03] p-4">
      <label className="flex flex-col gap-2 text-xs text-slate-400">Контекст<select value={kind} onChange={(e) => setKind(e.target.value as IntelligenceFlowKind)} className={input}><option value="surprise">Мой вкус</option><option value="profile">Персональное радио</option><option value="track">От трека</option><option value="artist">От исполнителя</option><option value="album">От альбома</option><option value="genre">От жанра</option><option value="playlist">От плейлиста</option></select></label>
      {(kind === "artist" || kind === "genre") && <label className="flex min-w-0 flex-1 flex-col gap-2 text-xs text-slate-400">{kind === "artist" ? "Исполнитель" : "Жанр"}<input aria-label={kind === "artist" ? "Исполнитель" : "Жанр"} value={label} onChange={(e) => setLabel(e.target.value)} placeholder={kind === "artist" ? "Название исполнителя" : "Например, alternative rock"} className={input} /></label>}
      {(kind === "track" || kind === "album") && <label className="flex min-w-0 flex-1 flex-col gap-2 text-xs text-slate-400">Из очереди и избранного<select aria-label="Трек для радио" value={selectedSeed?.id || ""} onChange={(e) => setSeedId(e.target.value)} className={`${input} max-w-full`}>{!seedTracks.length && <option value="">Сначала добавьте трек</option>}{seedTracks.map((t) => <option key={t.id} value={t.id}>{t.artist} · {kind === "album" ? t.album || t.title : t.title}</option>)}</select></label>}
      {kind === "playlist" && <label className="flex min-w-0 flex-1 flex-col gap-2 text-xs text-slate-400">Ваш плейлист<select aria-label="Плейлист для радио" value={playlistId} onChange={(e) => setPlaylistId(e.target.value)} className={input}><option value="">Выберите плейлист</option>{playlists.map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}</select></label>}
      <label className="flex flex-col gap-2 text-xs text-slate-400">Анти-повтор<select value={antiRepeat} aria-label="Анти-повтор" onChange={(e) => setAntiRepeat(e.target.value as typeof antiRepeat)} className={input}><option value="gentle">Мягкий · 6 часов</option><option value="normal">Обычный · сутки</option><option value="strict">Строгий · неделя</option></select></label>
      <button disabled={loading || !ready} onClick={() => void run("new")} className="inline-flex items-center gap-2 rounded-xl bg-violet-500 px-4 py-2.5 text-sm font-semibold text-white disabled:opacity-50"><Sparkles size={16} />Начать новую сессию</button>
    </section>
    {!online && <p role="status" className="rounded-xl bg-amber-500/10 p-3 text-sm text-amber-200">Нет сети. Сохранённая очередь остаётся доступной; для новых открытий могут понадобиться подключённые источники.</p>}
    {error && <p role="alert" className="rounded-xl border border-rose-400/30 bg-rose-500/10 p-3 text-sm text-rose-200">{error}</p>}
    <section className="flex flex-wrap items-center justify-between gap-3"><div><h2 className="text-xl font-semibold text-white">{loading ? "Ищем новые открытия…" : tracks.length ? `${tracks.length} композиций` : ended ? "Сессия завершена" : result.sessionId ? "Новых доступных композиций пока нет" : "Ваше следующее открытие"}</h2>{result.flow && <p className="mt-1 text-xs text-slate-500">Исключено: {result.flow.excluded.length} записей · {result.flow.excludedArtists.length} исполнителей. Повторы внутри сессии исключены во всех режимах.</p>}</div><div className="flex flex-wrap gap-2"><button disabled={!tracks.length || loading} onClick={() => play()} className={button}><Radio size={15} className="mr-2 inline" />Играть радио</button><button disabled={!tracks.length || saving} onClick={() => void savePlaylist()} className={button}>{saving ? "Сохраняем…" : "В плейлист"}</button><button disabled={loading || !result.sessionId} onClick={() => void run("next")} className={button}><RefreshCw size={15} className="mr-2 inline" />Следующая порция</button>{result.sessionId && <button disabled={loading} onClick={() => void run("stop")} className={button}>Завершить</button>}</div></section>
    {loading && <div role="status" className="flex items-center gap-3 rounded-xl bg-white/5 p-4 text-sm text-slate-400"><RefreshCw size={18} className="animate-spin" />Проверяем каталоги и доступность воспроизведения…</div>}
    {tracks.length > 0 ? <div className="rounded-2xl border border-white/10 bg-white/[.02] p-2">{tracks.map((track, index) => <div key={track.id} className="border-b border-white/5 last:border-0"><TrackRow track={track} index={index} active={queue[currentIndex]?.id === track.id} playing={isPlaying} onPlay={(t) => play(t)} score={feedback.scoreFor(track)} onRate={feedback.rate} rateDisabled={feedback.saving} showAlbum /><div className="mb-3 ml-8 flex flex-wrap gap-3 px-2 text-xs text-slate-500 sm:ml-14"><button disabled={loading} onClick={() => void run("exclude-track", { track })} className="hover:text-rose-300"><X size={12} className="mr-1 inline" />Исключить запись</button><button disabled={loading} onClick={() => void run("exclude-artist", { artist: track.primaryArtist || track.artists?.[0] || track.artist })} className="hover:text-rose-300">Исключить исполнителя</button>{track.album && <button onClick={() => navigate(`/albums/${encodeURIComponent(`${track.album}|${track.artist}`)}`, { state: { album: { title: track.album, artist: track.artist, seedTracks: [track] } } })} className="hover:text-white">Открыть альбом</button>}</div></div>)}</div> : !loading && <div className="rounded-2xl border border-dashed border-white/10 p-8 text-center text-slate-400"><Sparkles className="mx-auto mb-4 text-violet-400" size={32} /><p>{result.sessionId ? "Доступных новых записей недостаточно. Попробуйте другой режим, контекст или подключите ещё один источник." : ended ? "История и реакции сохранены. Новую сессию можно начать в любом режиме." : "Выберите степень неожиданности и начните сессию. Чем больше музыки вы слушаете и оцениваете, тем точнее подбор."}</p><Link to="/settings" className="mt-4 inline-block text-sm text-violet-300">Настроить источники</Link></div>}
  </div>;
}
