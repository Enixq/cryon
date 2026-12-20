import { IntelligencePanel } from "../shared/ui/IntelligencePanel";
import { useMemo } from "react";
import { Compass, Sparkles } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { listFavorites, listHistory, listPlaylists } from "../shared/api/client";
import { CollectionCard } from "../shared/ui/CollectionCard";
import { PageHeader } from "../shared/ui/PageHeader";
import { ListeningNavigation } from "../shared/ui/ListeningNavigation";
import { genres } from "../shared/data/genres";
import type { AccentColor } from "../shared/types";

export function HomePage() {
  const navigate = useNavigate();
  const { data: favorites = [] } = useQuery({ queryKey: ["favorites"], queryFn: listFavorites });
  const { data: history = [] } = useQuery({ queryKey: ["history"], queryFn: listHistory });
  const { data: playlists = [] } = useQuery({ queryKey: ["playlists"], queryFn: listPlaylists });
  const artists = useMemo(() => {
    const unique = new Map<string, { name: string; cover?: string }>();
    for (const track of [...favorites, ...history.map((row) => row.track)]) {
      const name = track.primaryArtist || track.artists?.[0] || track.artist;
      if (name && !unique.has(name.toLocaleLowerCase()))
        unique.set(name.toLocaleLowerCase(), { name, cover: track.coverUrl });
    }
    return [...unique.values()].slice(0, 8);
  }, [favorites, history]);
  const mixes: [string, string, string, AccentColor][] = [
    ["cryon-ai", "Cryon DJ", "Новые направления с Cryon DJ", "violet"],
    ["m1", "Мой микс", "Любимое и близкое вашему вкусу", "violet"],
    ["m2", "Радар новинок", "Новые релизы любимых артистов", "emerald"],
    ["for-you", "Специально для вас", "Подборка по вашему вкусу", "cyan"],
    ["m4", "Открытия недели", "Новые исполнители", "pink"],
    ["recent", "Недавно прослушано", "Недавняя история", "amber"],
    ["m3", "Любимые треки", "Сохранённые композиции", "rose"],
  ];
  return (
    <div className="flex min-w-0 flex-col gap-7 py-2 sm:gap-9">
      <PageHeader title="Ваша музыка" subtitle="Подборки, открытия и любимые исполнители" />
      <ListeningNavigation />
      <button
        type="button"
        onClick={() => navigate("/intelligence")}
        className="flex items-center justify-between rounded-2xl border border-violet-400/30 bg-gradient-to-r from-violet-500/20 to-fuchsia-500/10 p-5 text-left transition hover:border-violet-300"
      >
        <div>
          <p className="text-xs font-semibold uppercase tracking-[.2em] text-violet-300">
            Cryon Intelligence
          </p>
          <h2 className="mt-1 text-xl font-semibold text-white">Удиви меня</h2>
          <p className="mt-1 text-sm text-slate-400">
            Три режима персональных музыкальных открытий
          </p>
        </div>
        <Sparkles className="text-violet-300" size={28} />
      </button>
      <IntelligencePanel compact />
      <button
        type="button"
        onClick={() =>
          navigate(`/universe${artists[0] ? `?artist=${encodeURIComponent(artists[0].name)}` : ""}`)
        }
        className="flex items-center justify-between rounded-2xl border border-cyan-400/20 bg-cyan-500/[.06] p-5 text-left transition hover:border-cyan-300/50"
      >
        <div>
          <p className="text-xs font-semibold uppercase tracking-[.2em] text-cyan-300">
            Музыкальные открытия
          </p>
          <h2 className="mt-1 text-xl font-semibold text-white">Cryon Universe</h2>
          <p className="mt-1 text-sm text-slate-400">
            Исследуйте связи исполнителей и продолжайте маршрут от любимой музыки.
          </p>
        </div>
        <Compass className="text-cyan-300" size={28} />
      </button>
      <section>
        <h2 className="mb-3 text-lg font-semibold text-white">Для вас</h2>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(auto-fill,minmax(145px,1fr))]">
          {mixes.map(([id, title, subtitle, accent]) => (
            <CollectionCard
              key={id}
              title={title}
              subtitle={subtitle}
              accent={accent}
              catalogKind={`personal-${id}`}
              onOpen={() => navigate(`/collection/${id}`)}
            />
          ))}
        </div>
      </section>
      <section>
        <h2 className="mb-3 text-lg font-semibold text-white">Чарты</h2>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <CollectionCard
            title="Чарт России"
            subtitle="Популярное сейчас · доступные источники"
            accent="amber"
            catalogKind="russia-chart"
            onOpen={() => navigate("/collection/russia-chart")}
          />
          <CollectionCard
            title="Мировой чарт"
            subtitle="Популярные треки · Deezer"
            accent="cyan"
            catalogKind="world-chart"
            onOpen={() => navigate("/collection/world-chart")}
          />
        </div>
      </section>
      <section>
        <h2 className="mb-3 text-lg font-semibold text-white">По жанрам</h2>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(auto-fill,minmax(145px,1fr))]">
          {genres.map((genre) => (
            <CollectionCard
              key={genre.slug}
              title={genre.title}
              subtitle="Жанровая подборка"
              accent={genre.accent}
              catalogKind={genre.slug}
              onOpen={() => navigate(`/genre/${genre.slug}`)}
            />
          ))}
        </div>
      </section>
      {artists.length > 0 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold text-white">Ваши исполнители</h2>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(auto-fill,minmax(145px,1fr))]">
            {artists.map((artist) => (
              <CollectionCard
                key={artist.name}
                title={artist.name}
                subtitle="Популярное и новые релизы"
                cover={artist.cover}
                onOpen={() => navigate(`/artist/${encodeURIComponent(artist.name)}`)}
              />
            ))}
          </div>
        </section>
      )}
      {playlists.length > 0 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold text-white">Ваши плейлисты</h2>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(auto-fill,minmax(145px,1fr))]">
            {playlists.slice(0, 6).map((playlist) => (
              <CollectionCard
                key={playlist.id}
                title={playlist.title}
                subtitle={`${playlist.trackCount} треков`}
                cover={playlist.coverUrls?.[0]}
                covers={playlist.coverUrls}
                onOpen={() => navigate(`/playlists/${playlist.id}`)}
              />
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
