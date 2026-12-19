import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowLeft, Compass, Crosshair, List, Pin, Play, Radio, RefreshCw, X, ZoomIn, ZoomOut } from "lucide-react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { hasApiV1Runtime, relatedTracksV1 } from "../shared/api/v1";
import { universeArtist, type UniverseNode, type UniverseEdge } from "../shared/api/universe";
import { useTrackListPlayer } from "../store/playerStore";
import { Cover } from "../shared/ui/Cover";

const HISTORY = "cryon.universe.history", PINS = "cryon.universe.pins";
const labels = { credit: "Участие в записи", similar: "Похожесть по источнику", release: "Релиз исполнителя", recommendation: "Рекомендация Cryon" };
const colors = { credit: "#22d3ee", similar: "#34d399", release: "#38bdf8", recommendation: "#a78bfa" };
type Filter = "all" | keyof typeof labels;
type DisplayNode = UniverseNode & { edge?: UniverseEdge };
function read(key: string): string[] {
  try { const raw: unknown = JSON.parse(localStorage.getItem(key) || "[]"); return Array.isArray(raw) ? raw.filter((s): s is string => typeof s === "string").slice(-30) : []; } catch { return []; }
}
function save(key: string, names: string[]) { try { localStorage.setItem(key, JSON.stringify(names)); } catch { /* private or full storage */ } }

export function UniversePage() {
  const navigate = useNavigate(), [params, setParams] = useSearchParams();
  const [history, setHistory] = useState(() => read(HISTORY)), [pins, setPins] = useState(() => read(PINS));
  const seed = params.get("artist")?.trim() || history[history.length - 1] || "";
  const [input, setInput] = useState(seed), [selectedId, setSelectedId] = useState("");
  const [view, setView] = useState<"map" | "list">("map"), [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState(""), [hidden, setHidden] = useState<string[]>([]), [limit, setLimit] = useState(9);
  const [personal, setPersonal] = useState(false), [refresh, setRefresh] = useState(0);
  const [scale, setScale] = useState(1), [offset, setOffset] = useState({ x: 0, y: 0 });
  const [contextNode, setContextNode] = useState<DisplayNode>();
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const drag = useRef<{ x: number; y: number; ox: number; oy: number } | null>(null), pinch = useRef<number | undefined>(undefined);
  const player = useTrackListPlayer();
  const query = useQuery({ queryKey: ["universe", seed, refresh], queryFn: ({ signal }) => universeArtist(seed, signal, refresh > 0), enabled: !!seed && hasApiV1Runtime(), staleTime: 300_000, retry: false });
  const graph = query.data, seedTrack = graph?.nodes.find((n) => n.id === graph.rootId)?.tracks?.[0];
  // Read the existing recommendation engine without replacing the active DJ flow.
  const recommendations = useQuery({ queryKey: ["universeRecommendations", seed, seedTrack?.id], queryFn: () => relatedTracksV1(seedTrack!, 8), enabled: personal && !!seedTrack && hasApiV1Runtime(), staleTime: 300_000, retry: false });
  useEffect(() => {
    setInput(seed); setSelectedId(""); setHidden([]); setLimit(9); setFilter("all"); setSearch(""); setContextNode(undefined);
    setOffset({ x: 0, y: 0 }); setScale(window.innerWidth < 640 ? .65 : 1);
    if (seed) setHistory((previous) => { const next = previous[previous.length - 1] === seed ? previous : [...previous, seed].slice(-30); save(HISTORY, next); return next; });
  }, [seed]);
  const nodes = useMemo(() => {
    if (!graph) return [];
    const result: DisplayNode[] = graph.nodes.map((n) => ({ ...n, edge: graph.edges.find((e) => e.to === n.id) }));
    const seen = new Set(result.filter((n) => n.kind === "artist").map((n) => n.name.toLocaleLowerCase()));
    for (const track of personal ? recommendations.data || [] : []) {
      const name = track.primaryArtist || track.artist;
      if (seen.has(name.toLocaleLowerCase())) continue;
      seen.add(name.toLocaleLowerCase());
      const id = `recommendation:${track.id}`;
      result.push({ id, name, kind: "artist", identity: "recommendation", artworkUrl: track.coverUrl, tracks: [track], edge: { id: `edge:${id}`, from: graph.rootId, to: id, kind: "recommendation", provider: "Cryon Intelligence", evidence: track.recommendationReason || "Подбор существующего рекомендательного движка Cryon по композиции исполнителя.", fetchedAtMs: Date.now() } });
    }
    return result;
  }, [graph, personal, recommendations.data]);
  const filtered = nodes.filter((n) => n.id === graph?.rootId || (!hidden.includes(n.id) && (filter === "all" || n.edge?.kind === filter) && n.name.toLocaleLowerCase().includes(search.toLocaleLowerCase().trim())));
  const visible = filtered.slice(0, limit + 1), selected = visible.find((n) => n.id === selectedId) || visible[0];
  const points = new Map(visible.map((n, i) => { const a = (i - 1) / Math.max(visible.length - 1, 1) * Math.PI * 2 - Math.PI / 2; return [n.id, i ? { x: Math.cos(a) * 240, y: Math.sin(a) * 195 } : { x: 0, y: 0 }]; }));
  const explore = (name: string) => setParams({ artist: name });
  function back() { const previous = history.slice(0, -1); if (previous.length) { save(HISTORY, previous); setHistory(previous); explore(previous[previous.length - 1]); } }
  function togglePin(name: string) { const next = pins.includes(name) ? pins.filter((p) => p !== name) : [...pins, name].slice(-30); save(PINS, next); setPins(next); setContextNode(undefined); }
  function openPage(n: DisplayNode) {
    if (n.release) navigate(`/albums/${encodeURIComponent(n.release.id || n.release.title)}`, { state: { album: { service: n.release.service, albumId: n.release.id, title: n.release.title, artist: seed, coverUrl: n.release.artworkUrl, externalUrl: n.externalUrl } } });
    else navigate(`/artist/${encodeURIComponent(n.name)}`);
  }
  const zoom = (delta: number) => setScale((s) => Math.min(2, Math.max(.35, s + delta)));
  function pointerDown(e: React.PointerEvent<HTMLDivElement>) {
    if ((e.target as HTMLElement).closest("button")) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY }); e.currentTarget.setPointerCapture(e.pointerId);
    const p = [...pointers.current.values()];
    if (p.length === 2) { pinch.current = Math.hypot(p[0].x - p[1].x, p[0].y - p[1].y); drag.current = null; }
    else drag.current = { x: e.clientX, y: e.clientY, ox: offset.x, oy: offset.y };
  }
  function pointerMove(e: React.PointerEvent<HTMLDivElement>) {
    if (!pointers.current.has(e.pointerId)) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY }); const p = [...pointers.current.values()];
    if (p.length === 2 && pinch.current) { const distance = Math.hypot(p[0].x - p[1].x, p[0].y - p[1].y); setScale((s) => Math.min(2, Math.max(.35, s * distance / pinch.current!))); pinch.current = distance; }
    else if (drag.current) setOffset({ x: drag.current.ox + e.clientX - drag.current.x, y: drag.current.oy + e.clientY - drag.current.y });
  }
  function pointerUp(e: React.PointerEvent<HTMLDivElement>) { pointers.current.delete(e.pointerId); pinch.current = undefined; drag.current = null; }
  const button = "rounded-xl border border-white/10 px-3 py-2 text-sm text-slate-300 hover:bg-white/10 disabled:opacity-40";
  return <div className="mx-auto flex w-full max-w-[1400px] flex-col gap-5 py-2">
    <header className="flex flex-wrap justify-between gap-4"><div><button onClick={() => navigate(-1)} className="mb-3 flex items-center gap-2 text-sm text-slate-400"><ArrowLeft size={16} />Назад</button><p className="flex items-center gap-2 text-xs font-semibold uppercase tracking-[.2em] text-cyan-300"><Compass size={20} />Cryon Universe</p><h1 className="mt-2 text-3xl font-semibold text-white">Музыкальные связи</h1><p className="mt-2 max-w-xl text-sm text-slate-400">От любимого исполнителя — к новым направлениям. Источники связей и персональные рекомендации указаны отдельно.</p></div><form className="flex items-end gap-2" onSubmit={(e) => { e.preventDefault(); if (input.trim()) explore(input.trim()); }}><input value={input} onChange={(e) => setInput(e.target.value)} aria-label="Исполнитель для Universe" placeholder="Исполнитель" maxLength={200} className="w-36 rounded-xl border border-white/10 bg-transparent px-3 py-2.5 text-sm text-white sm:w-44" /><button className="rounded-xl bg-violet-500 px-4 py-2.5 text-sm text-white">Исследовать</button></form></header>
    {(history.length > 0 || pins.length > 0) && <div className="flex flex-wrap items-center gap-2"><button disabled={history.length < 2} className={button} onClick={back}>← Предыдущий узел</button>{history.length > 1 && <button className={button} onClick={() => explore(history[0])}>К началу</button>}{pins.map((name) => <button key={name} className={button} onClick={() => explore(name)}><Pin className="mr-1 inline" size={12} />{name}</button>)}<button className="ml-auto p-2 text-xs text-slate-400" onClick={() => { save(HISTORY, []); setHistory([]); setParams({}); }}>Новое исследование</button></div>}
    {!seed && <section className="rounded-2xl border border-white/10 p-8 text-slate-400"><h2 className="text-xl font-semibold text-white">Начните с исполнителя</h2><p className="mt-2 text-sm">Введите имя или откройте Universe из карточки исполнителя. Исследование не меняет ваши музыкальные предпочтения.</p></section>}
    {!!seed && !hasApiV1Runtime() && <p role="status" className="text-slate-400">Откройте Cryon с работающим музыкальным ядром, чтобы загрузить реальные связи.</p>}
    {query.isFetching && <p role="status" className="text-slate-400">Загружаем ближайшие связи…</p>}
    {query.isError && <p role="alert" className="text-rose-300">Не удалось загрузить карту. <button className="underline" onClick={() => void query.refetch()}>Повторить</button></p>}
    {graph?.warnings?.map((w) => <p key={w} role="status" className="text-sm text-amber-200">{w}</p>)}
    {graph && <><div className="flex flex-wrap items-center gap-2 rounded-2xl border border-white/10 p-3"><span className="mr-auto text-sm text-slate-300">{seed} · {visible.length} из {nodes.length} узлов{graph.cached ? graph.stale ? " · сохранённая карта" : " · из кэша" : ""}</span><input aria-label="Фильтр узлов Universe" placeholder="Найти на карте" value={search} onChange={(e) => setSearch(e.target.value)} className="w-32 rounded-lg border border-white/10 bg-transparent px-2 py-1.5 text-xs text-white" /><select aria-label="Тип связи" value={filter} onChange={(e) => setFilter(e.target.value as Filter)} className="rounded-lg border border-white/10 bg-[#101323] p-2 text-xs text-slate-300"><option value="all">Все связи</option>{Object.entries(labels).map(([k, label]) => <option key={k} value={k}>{label}</option>)}</select><button className={button} aria-pressed={view === "map"} onClick={() => setView("map")}><Compass size={14} className="mr-1 inline" />Карта</button><button className={button} aria-pressed={view === "list"} onClick={() => setView("list")}><List size={14} className="mr-1 inline" />Список</button><button className={button} aria-label="Обновить связи" disabled={query.isFetching} onClick={() => setRefresh((r) => r + 1)}><RefreshCw size={15} /></button></div>
      <div className="flex flex-wrap items-center gap-3 text-xs text-slate-400"><label className="flex items-center gap-2"><input type="checkbox" checked={personal} onChange={(e) => setPersonal(e.target.checked)} />Добавить рекомендации Intelligence</label>{recommendations.isFetching && <span>Подбираем музыку…</span>}{recommendations.isError && <span>Рекомендации сейчас недоступны.</span>}{hidden.length > 0 && <button className="underline" onClick={() => setHidden([])}>Вернуть скрытые узлы ({hidden.length})</button>}{filtered.length > visible.length && <button className="text-cyan-300" onClick={() => setLimit((l) => l + 8)}>Показать ещё {Math.min(8, filtered.length - visible.length)}</button>}</div>
      <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_320px]">
        {view === "map" ? <div aria-label="Карта музыкальных связей" className="relative h-[500px] touch-none overflow-hidden rounded-2xl border border-cyan-400/15 bg-[#080b18] sm:h-[560px]" onPointerDown={pointerDown} onPointerMove={pointerMove} onPointerUp={pointerUp} onPointerCancel={pointerUp} onWheel={(e) => zoom(-e.deltaY * .001)}>
          <div className="absolute right-3 top-3 z-30 flex rounded-xl border border-white/10 bg-[#101323] p-1"><button className="p-2 text-slate-300" aria-label="Уменьшить" onClick={() => zoom(-.15)}><ZoomOut size={16} /></button><button className="p-2 text-slate-300" aria-label="Центрировать карту" onClick={() => { setOffset({ x: 0, y: 0 }); setScale(window.innerWidth < 640 ? .65 : 1); }}><Crosshair size={16} /></button><button className="p-2 text-slate-300" aria-label="Увеличить" onClick={() => zoom(.15)}><ZoomIn size={16} /></button></div>
          <div className="absolute left-1/2 top-1/2" style={{ transform: `translate(${offset.x}px, ${offset.y}px) scale(${scale})` }}><svg className="pointer-events-none absolute -left-[400px] -top-[260px] h-[520px] w-[800px] overflow-visible" viewBox="-400 -260 800 520" aria-hidden="true">{visible.slice(1).map((n) => { const p = points.get(n.id)!; return <line key={n.id} x1={0} y1={0} x2={p.x} y2={p.y} stroke={colors[n.edge?.kind || "credit"]} strokeOpacity={selected?.id === n.id ? 1 : .4} strokeWidth={1.5} strokeDasharray={n.edge?.kind === "recommendation" ? "6 7" : n.edge?.kind === "similar" ? "3 3" : undefined} />; })}</svg>{visible.map((n) => { const p = points.get(n.id)!, isRoot = n.id === graph.rootId; return <button key={n.id} aria-label={`Открыть узел ${n.name}`} title={`${n.name} · ${n.edge ? labels[n.edge.kind] + " · " + n.edge.provider : "Исходный исполнитель"}`} className="absolute flex w-28 -translate-x-1/2 -translate-y-1/2 flex-col items-center" style={{ left: p.x, top: p.y, zIndex: selected?.id === n.id ? 20 : 10 }} onClick={() => { setSelectedId(n.id); setContextNode(undefined); }} onContextMenu={(e) => { e.preventDefault(); setSelectedId(n.id); setContextNode(n); }}><span className={`overflow-hidden border-2 ${isRoot ? "h-24 w-24" : "h-16 w-16"} ${n.kind === "album" ? "rounded-xl" : "rounded-full"}`} style={{ borderColor: n.edge ? colors[n.edge.kind] : "#cffafe", boxShadow: selected?.id === n.id ? "0 0 28px #22d3ee50" : undefined }}><Cover src={n.artworkUrl} alt="" accent={n.edge?.kind === "recommendation" ? "violet" : "cyan"} className="h-full w-full" rounded={n.kind === "album" ? "rounded-xl" : "rounded-full"} iconSize={24} /></span><span className="mt-1 w-full truncate text-center text-xs font-medium text-white">{n.name}</span><span className="text-center text-[10px] text-slate-500">{n.edge ? labels[n.edge.kind] : "Исходный исполнитель"}</span></button>; })}</div>
          {contextNode && <div role="menu" className="absolute bottom-16 right-3 z-40 flex flex-col rounded-xl border border-white/10 bg-[#181a2c] p-2 shadow-xl"><button className={button} onClick={() => { explore(contextNode.name); setContextNode(undefined); }}>Исследовать связи</button><button className={button} onClick={() => togglePin(contextNode.name)}>Закрепить / открепить</button><button className={button} onClick={() => { setHidden((h) => [...h, contextNode.id]); setContextNode(undefined); }}>Скрыть с карты</button></div>}
          <div className="absolute bottom-3 left-3 right-3 flex flex-wrap gap-x-3 gap-y-1 rounded-xl bg-[#080b18]/90 p-2 text-[10px] text-slate-400">{Object.entries(labels).map(([k, label]) => <span key={k} style={{ color: colors[k as keyof typeof colors] }}>● {label}</span>)}<span className="w-full">Перетаскивайте карту · масштабируйте колесом или двумя пальцами</span></div>
        </div> : <div className="grid gap-2 sm:grid-cols-2">{visible.map((n) => <button key={n.id} onClick={() => setSelectedId(n.id)} className={`flex items-center gap-3 rounded-xl border p-3 text-left ${selected?.id === n.id ? "border-cyan-400/50 bg-cyan-400/5" : "border-white/10"}`}><Cover src={n.artworkUrl} alt="" accent="cyan" className="h-12 w-12 shrink-0" rounded="rounded-xl" iconSize={20} /><span className="min-w-0"><strong className="block truncate text-sm text-white">{n.name}</strong><span className="text-xs text-slate-400">{n.edge ? `${labels[n.edge.kind]} · ${n.edge.provider}` : "Исходный исполнитель"}</span></span></button>)}</div>}
        <aside className="flex flex-col gap-4 rounded-2xl border border-white/10 bg-white/[.02] p-5">{selected && <><div className="flex items-center gap-3"><Cover src={selected.artworkUrl} alt="" accent="cyan" className="h-16 w-16 shrink-0" rounded="rounded-xl" iconSize={24} /><h2 className="min-w-0 break-words text-xl font-semibold text-white">{selected.name}</h2></div><p className="text-xs font-semibold text-cyan-300">{selected.edge ? labels[selected.edge.kind] : "Исходный исполнитель"}</p><p className="text-sm leading-relaxed text-slate-400">{selected.edge?.evidence || "Исследование по имени. Если существуют одноимённые исполнители, проверьте источник перед переходом к их музыке."}</p>{selected.edge && <div className="space-y-1 break-words text-xs text-slate-500"><p>Источник: <span className="text-slate-300">{selected.edge.provider}</span></p>{selected.edge.externalId && <p>ID записи: {selected.edge.externalId}</p>}<p>Получено: {new Date(selected.edge.fetchedAtMs).toLocaleString("ru-RU")}</p>{selected.identity === "unresolved-credit" && <p>Личность исполнителя не подтверждена внешним ID.</p>}{selected.edge.matchKind === "provider-rank" && <p>Порядок похожести задан источником; числовая уверенность не предоставлена.</p>}{selected.edge.externalUrl?.startsWith("https://") && <a href={selected.edge.externalUrl} target="_blank" rel="noreferrer" className="inline-block text-cyan-300 underline">Посмотреть источник</a>}</div>}<div className="flex flex-wrap gap-2">{!!selected.tracks?.length && <button className="flex items-center gap-2 rounded-xl bg-violet-500 px-3 py-2 text-sm text-white" onClick={() => player.playTrack(selected.tracks![0], selected.tracks!)}><Play size={14} fill="currentColor" />Слушать</button>}<button className={button} onClick={() => openPage(selected)}>{selected.kind === "album" ? "Открыть альбом" : "Страница исполнителя"}</button>{selected.kind === "artist" && <><button className={button} onClick={() => explore(selected.name)}>Исследовать связи</button><button className={button} onClick={() => navigate(`/intelligence?kind=artist&label=${encodeURIComponent(selected.name)}`)}><Radio size={14} className="mr-1 inline" />Радио</button><button className={button} aria-pressed={pins.includes(selected.name)} onClick={() => togglePin(selected.name)}><Pin size={14} className="mr-1 inline" />{pins.includes(selected.name) ? "Открепить" : "Закрепить"}</button></>}{selected.id !== graph.rootId && <button className={button} onClick={() => setHidden((h) => [...h, selected.id])}><X size={14} className="mr-1 inline" />Скрыть</button>}</div></>}{graph.edges.length === 0 && <p className="text-sm text-slate-500">Подтверждённых связей пока нет. Попробуйте другого исполнителя или обновите карту при появлении сети.</p>}</aside>
      </div></>}
  </div>;
}
export default UniversePage;
