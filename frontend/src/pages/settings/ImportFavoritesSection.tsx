import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { FolderOpen, Check, CircleHelp, Download, RefreshCw, Music2, Link2, SlidersHorizontal, Settings2, Activity, Trash2, ChevronDown, ChevronUp } from "lucide-react";
import { cn } from "../../shared/lib/cn";
import { ServiceIcon } from "../../shared/ui/ServiceIcon";
import { hasNativeAndroidPlayer } from "../../shared/lib/nativeAndroidPlayer";
import type { SourceId, Track } from "../../shared/types";
import { apiV1BaseUrl, hasApiV1Runtime, spotifyFileImportV1 } from "../../shared/api/v1";
import { Section } from "./SettingsControls";
import { getSetting, setSetting, setYandexToken, yandexTokenConnected, startYandexLogin, onYandexConnected, setLastFMKey, lastfmConnected, resetAllData, setSpotifyCredentials, spotifyConnected, setSoundCloudClientID, soundcloudConnected, setYouTubeAPIKey, youtubeConnected, importFavorites, importSpotifyLibraryExport, previewSpotifyLibraryExport, startSpotifyLogin, listAccountConnections, setOAuthApplicationConfig, type FavoritesImportResult } from "../../shared/api/client";
import { useFavoriteIds } from "../../shared/lib/useFavorites";
import { mapTracks, splitTrackId } from "../../shared/api/mappers";
import type { domain } from "../../../wailsjs/go/models";

export function ImportFavoritesSection() {
  const [message, setMessage] = useState<string | null>(null);
  const [lastResult, setLastResult] = useState<FavoritesImportResult | null>(null);
  const [spotifyPreview, setSpotifyPreview] = useState<{
    path?: string;
    file?: File;
    tracks: Track[];
  } | null>(null);
  const spotifyFileInput = useRef<HTMLInputElement | null>(null);
  const [selectedSpotifyIds, setSelectedSpotifyIds] = useState<Set<string>>(new Set());
  const [source, setSource] = useState<"yandex" | "spotify">("yandex");
  const queryClient = useQueryClient();
  const favoriteIds = useFavoriteIds();
  const mutation = useMutation({
    mutationFn: () => importFavorites(source),
    onSuccess: (result) => {
      setLastResult(result);
      setMessage(
        `Импорт завершён: найдено ${result.found}, добавлено ${result.imported}, уже было ${result.skipped}.`,
      );
    },
    onError: (error) =>
      setMessage(error instanceof Error ? error.message : "Не удалось импортировать избранное."),
  });
  const spotifyExportMutation = useMutation({
    mutationFn: async (selection: { path?: string; file?: File; trackIds: string[] }) => {
      if (selection.file)
        return (await spotifyFileImportV1(
          selection.file,
          "import",
          selection.trackIds.map((id) => splitTrackId(id).rawId),
        )) as FavoritesImportResult;
      if (!selection.path) throw new Error("Выберите файл выгрузки");
      return importSpotifyLibraryExport({ path: selection.path, trackIds: selection.trackIds });
    },
    onSuccess: (result) => {
      queryClient.invalidateQueries({ queryKey: ["favorites"] });
      setSpotifyPreview(null);
      setLastResult(result);
      setMessage(
        `Импорт завершён: найдено ${result.found}, добавлено ${result.imported}, уже было ${result.skipped}.`,
      );
    },
    onError: (error) =>
      setMessage(
        error instanceof Error ? error.message : "Не удалось импортировать выгрузку Spotify.",
      ),
  });
  const spotifyPreviewMutation = useMutation({
    mutationFn: previewSpotifyLibraryExport,
    onSuccess: (result) => {
      if (result) {
        setSpotifyPreview(result);
        setSelectedSpotifyIds(new Set(result.tracks.map((track) => track.id)));
        setLastResult(null);
        setMessage(null);
      }
    },
    onError: (error) =>
      setMessage(error instanceof Error ? error.message : "Не удалось прочитать выгрузку Spotify."),
  });
  const mobileSpotifyPreview = useMutation({
    mutationFn: async (file: File) => ({
      file,
      tracks: mapTracks((await spotifyFileImportV1(file, "preview")) as domain.Track[]),
    }),
    onSuccess: (result) => {
      setSpotifyPreview(result);
      setSelectedSpotifyIds(new Set(result.tracks.map((track) => track.id)));
      setLastResult(null);
      setMessage(null);
    },
    onError: (error) =>
      setMessage(error instanceof Error ? error.message : "Не удалось прочитать выгрузку Spotify."),
  });

  return (
    <Section
      title="Импорт избранного"
      description="Перенесите любимые треки из подключённого сервиса в локальное избранное Cryon. Повторный импорт безопасен: дубликаты не создаются."
    >
      <div className="flex flex-col gap-3 rounded-xl bg-white/[0.05] p-4">
        <div className="flex items-center gap-3">
          <ServiceIcon id={source} size={32} badge />
          <div className="flex-1">
            <div className="font-medium text-white">
              {source === "yandex" ? "Yandex Music" : "Spotify"}
            </div>
            <p className="text-xs text-slate-400">
              {source === "yandex"
                ? "Требуется OAuth-токен из раздела выше."
                : "Без OAuth: скачайте архив данных Spotify и выберите его здесь. Файл остаётся на этом компьютере."}
            </p>
          </div>
          <button
            type="button"
            onClick={() =>
              source === "spotify"
                ? hasNativeAndroidPlayer()
                  ? spotifyFileInput.current?.click()
                  : spotifyPreviewMutation.mutate()
                : mutation.mutate()
            }
            disabled={
              mutation.isPending ||
              spotifyExportMutation.isPending ||
              spotifyPreviewMutation.isPending ||
              mobileSpotifyPreview.isPending
            }
            className="inline-flex items-center gap-2 rounded-lg bg-[#a855f7] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:cursor-not-allowed disabled:opacity-50"
          >
            <Download size={16} />
            {mutation.isPending || spotifyExportMutation.isPending
              ? "Импорт…"
              : spotifyPreviewMutation.isPending
                ? "Читаем файл…"
                : source === "spotify"
                  ? "Выбрать выгрузку"
                  : "Импортировать"}
          </button>
        </div>
        <input
          ref={spotifyFileInput}
          type="file"
          accept=".zip,.json,application/zip,application/json"
          className="hidden"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = "";
            if (file) mobileSpotifyPreview.mutate(file);
          }}
        />
        <div className="flex gap-2">
          {(["yandex", "spotify"] as const).map((id) => (
            <button
              key={id}
              type="button"
              onClick={() => {
                setSource(id);
                setMessage(null);
              }}
              disabled={mutation.isPending}
              className={cn(
                "rounded-lg px-3 py-1.5 text-xs font-medium transition-colors",
                source === id
                  ? "bg-white/15 text-white"
                  : "bg-white/5 text-slate-400 hover:bg-white/10",
              )}
            >
              {id === "yandex" ? "Yandex Music" : "Spotify"}
            </button>
          ))}
        </div>
        {source === "spotify" && (
          <p className="text-xs text-slate-500">
            В Spotify откройте Account → Privacy settings → Download your data. После получения
            архива выберите ZIP или файл YourLibrary.json.
          </p>
        )}
        {source === "spotify" && spotifyPreview && (
          <div className="rounded-xl bg-black/20 p-3">
            <p className="text-sm font-medium text-white">
              Найдено треков: {spotifyPreview.tracks.length}
            </p>
            <p className="mt-1 text-xs text-slate-400">
              Отмечено: {selectedSpotifyIds.size}. Пока ничего не добавлено в избранное.
            </p>
            <div className="mt-2 flex gap-3 text-xs text-slate-300">
              <button
                type="button"
                onClick={() =>
                  setSelectedSpotifyIds(new Set(spotifyPreview.tracks.map((track) => track.id)))
                }
                className="hover:text-white"
              >
                Выбрать все
              </button>
              <button
                type="button"
                onClick={() => setSelectedSpotifyIds(new Set())}
                className="hover:text-white"
              >
                Снять выбор
              </button>
            </div>
            <ul className="mt-2 max-h-40 space-y-1 overflow-y-auto text-xs text-slate-300">
              {spotifyPreview.tracks.map((track, index) => (
                <li key={track.id + index}>
                  <label className="flex items-center gap-2 py-1">
                    <input
                      type="checkbox"
                      checked={selectedSpotifyIds.has(track.id)}
                      onChange={(event) =>
                        setSelectedSpotifyIds((previous) => {
                          const next = new Set(previous);
                          if (event.target.checked) next.add(track.id);
                          else next.delete(track.id);
                          return next;
                        })
                      }
                    />
                    <span className="min-w-0 flex-1 truncate">
                      {track.artist} — {track.title}
                    </span>
                    {favoriteIds.has(track.id) && (
                      <span className="shrink-0 text-slate-500">Уже в избранном</span>
                    )}
                  </label>
                </li>
              ))}
            </ul>
            <div className="mt-3 flex gap-2">
              <button
                type="button"
                onClick={() =>
                  spotifyExportMutation.mutate({
                    path: spotifyPreview.path,
                    file: spotifyPreview.file,
                    trackIds: [...selectedSpotifyIds],
                  })
                }
                disabled={spotifyExportMutation.isPending || selectedSpotifyIds.size === 0}
                className="rounded-lg bg-[#a855f7] px-3 py-2 text-sm text-white disabled:opacity-50"
              >
                Добавить выбранные
              </button>
              <button
                type="button"
                onClick={() => setSpotifyPreview(null)}
                disabled={spotifyExportMutation.isPending}
                className="rounded-lg bg-white/10 px-3 py-2 text-sm text-slate-300 disabled:opacity-50"
              >
                Отмена
              </button>
            </div>
          </div>
        )}
        {message && (
          <p
            className={cn(
              "text-sm",
              mutation.isError ||
                spotifyExportMutation.isError ||
                spotifyPreviewMutation.isError ||
                mobileSpotifyPreview.isError
                ? "text-rose-300"
                : "text-emerald-300",
            )}
          >
            {message}
          </p>
        )}
        {lastResult && (
          <div className="grid grid-cols-3 gap-2 text-center">
            <div className="rounded-lg bg-black/15 p-2">
              <div className="text-lg font-semibold text-white">{lastResult.found}</div>
              <div className="text-[11px] text-slate-400">Найдено</div>
            </div>
            <div className="rounded-lg bg-black/15 p-2">
              <div className="text-lg font-semibold text-emerald-300">{lastResult.imported}</div>
              <div className="text-[11px] text-slate-400">Добавлено</div>
            </div>
            <div className="rounded-lg bg-black/15 p-2">
              <div className="text-lg font-semibold text-slate-300">{lastResult.skipped}</div>
              <div className="text-[11px] text-slate-400">Уже было</div>
            </div>
          </div>
        )}
      </div>
    </Section>
  );
}
