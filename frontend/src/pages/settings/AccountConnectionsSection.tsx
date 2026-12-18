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

export function AccountConnectionsSection() {
  const queryClient = useQueryClient();
  const { data: connections = [], isLoading } = useQuery({
    queryKey: ["accountConnections"],
    queryFn: listAccountConnections,
  });
  const [values, setValues] = useState<Record<string, { clientID: string; clientSecret: string }>>(
    {},
  );
  const mutation = useMutation({
    mutationFn: ({
      service,
      clientID,
      clientSecret,
    }: {
      service: "spotify" | "youtube" | "soundcloud";
      clientID: string;
      clientSecret: string;
    }) => setOAuthApplicationConfig(service, clientID, clientSecret),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["accountConnections"] }),
  });
  const spotifyLoginMutation = useMutation({
    mutationFn: startSpotifyLogin,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["accountConnections"] }),
  });

  return (
    <Section
      title="Аккаунты и импорт медиатеки"
      description="Отдельно от ключей поиска настройте OAuth-приложения, чтобы далее подключать личные аккаунты и импортировать избранное или плейлисты. Секреты сохраняются только локально и никогда не показываются интерфейсу."
    >
      <div className="flex flex-col gap-3">
        {isLoading ? (
          <p className="text-sm text-slate-400">Загрузка интеграций…</p>
        ) : (
          connections.map((connection) => {
            const isYandex = connection.service === "yandex";
            const oauthService: "spotify" | "youtube" | "soundcloud" | null = isYandex
              ? null
              : (connection.service as "spotify" | "youtube" | "soundcloud");
            const value = values[connection.service] ?? { clientID: "", clientSecret: "" };
            const needsSecret = connection.service === "soundcloud";
            const canSave =
              value.clientID.trim().length > 0 &&
              (!needsSecret || value.clientSecret.trim().length > 0);
            const canStartSpotifyLogin =
              connection.service === "spotify" &&
              connection.oauthConfigured &&
              !connection.accountConnected;
            const setValue = (field: "clientID" | "clientSecret", next: string) => {
              setValues((previous) => ({
                ...previous,
                [connection.service]: { ...value, [field]: next },
              }));
            };
            return (
              <div key={connection.service} className="rounded-xl bg-white/[0.05] p-4">
                <div className="flex items-start gap-3">
                  <ServiceIcon id={connection.service} size={32} badge />
                  <div className="flex-1">
                    <div className="font-medium text-white">{connection.name}</div>
                    <p className="mt-1 text-xs text-slate-400">{connection.setupHint}</p>
                    <div className="mt-2 flex flex-wrap gap-2 text-xs">
                      <span
                        className={
                          connection.oauthConfigured ? "text-emerald-400" : "text-amber-300"
                        }
                      >
                        {connection.oauthConfigured
                          ? "OAuth-приложение настроено"
                          : "OAuth-приложение не настроено"}
                      </span>
                      <span
                        className={
                          connection.accountConnected ? "text-emerald-400" : "text-slate-500"
                        }
                      >
                        {connection.accountConnected
                          ? "Аккаунт подключён"
                          : "Аккаунт ещё не подключён"}
                      </span>
                    </div>
                  </div>
                </div>
                {isYandex ? (
                  <p className="mt-3 text-xs text-slate-400">
                    Yandex Music использует токен из секции выше. Импорт избранного уже доступен
                    после подключения.
                  </p>
                ) : (
                  <div className="mt-3 flex flex-col gap-2">
                    <input
                      type="text"
                      value={value.clientID}
                      onChange={(event) => setValue("clientID", event.target.value)}
                      placeholder="OAuth Client ID"
                      className="rounded-xl bg-black/20 px-3 py-2 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
                      autoComplete="off"
                      spellCheck={false}
                    />
                    {needsSecret && (
                      <input
                        type="password"
                        value={value.clientSecret}
                        onChange={(event) => setValue("clientSecret", event.target.value)}
                        placeholder="OAuth Client Secret"
                        className="rounded-xl bg-black/20 px-3 py-2 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
                        autoComplete="off"
                        spellCheck={false}
                      />
                    )}
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <span className="text-xs text-slate-500">
                        {connection.canImportLibrary
                          ? "Импорт доступен"
                          : connection.service === "spotify"
                            ? "Перед первым входом добавьте Redirect URI http://127.0.0.1:8888/callback в Spotify Dashboard."
                            : "Вход и импорт будут доступны после запуска OAuth."}
                      </span>
                      <div className="flex gap-2">
                        {canStartSpotifyLogin && (
                          <button
                            type="button"
                            onClick={() => spotifyLoginMutation.mutate()}
                            disabled={spotifyLoginMutation.isPending}
                            className="rounded-lg bg-emerald-600 px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-40"
                          >
                            {spotifyLoginMutation.isPending
                              ? "Открываем браузер…"
                              : "Войти в Spotify"}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() =>
                            oauthService &&
                            mutation.mutate({
                              service: oauthService,
                              clientID: value.clientID.trim(),
                              clientSecret: value.clientSecret.trim(),
                            })
                          }
                          disabled={!canSave || mutation.isPending}
                          className="rounded-lg bg-[#a855f7] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
                        >
                          {mutation.isPending ? "Сохранение…" : "Сохранить OAuth"}
                        </button>
                      </div>
                    </div>
                    {connection.service === "spotify" && spotifyLoginMutation.isError && (
                      <p className="text-xs text-rose-300">
                        {spotifyLoginMutation.error instanceof Error
                          ? spotifyLoginMutation.error.message
                          : "Не удалось начать вход Spotify."}
                      </p>
                    )}
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>
    </Section>
  );
}
