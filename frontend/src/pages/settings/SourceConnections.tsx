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

interface SectionAnchorProps {
  anchorRef?: React.RefObject<HTMLDivElement | null>;
}

export function YandexTokenSection({ anchorRef }: SectionAnchorProps) {
  const [token, setToken] = useState("");
  const [connected, setConnected] = useState(false);
  const [saving, setSaving] = useState(false);
  // После открытия браузера показываем поле для вставки токена и подсказку.
  const [awaitingPaste, setAwaitingPaste] = useState(false);
  const [deviceLogin, setDeviceLogin] = useState<{
    code: string;
    interval: number;
    expiresIn: number;
  } | null>(null);
  const [deviceError, setDeviceError] = useState("");

  const startDeviceLogin = async () => {
    setSaving(true);
    setDeviceError("");
    setDeviceLogin(null);
    try {
      const response = await fetch(apiV1BaseUrl() + "/v1/auth/yandex/device/start", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      const result = (await response.json()) as {
        code?: string;
        interval?: number;
        expiresIn?: number;
        error?: string;
      };
      if (!response.ok || !result.code) throw new Error(result.error || "Яндекс не выдал код");
      setDeviceLogin({
        code: result.code,
        interval: result.interval || 5,
        expiresIn: result.expiresIn || 300,
      });
    } catch (error) {
      setDeviceError(error instanceof Error ? error.message : "Не удалось получить код");
    } finally {
      setSaving(false);
    }
  };

  const openDeviceVerification = async () => {
    try {
      const host = window as Window & {
        CryonAndroid?: { openYandexVerification?: () => void };
        go?: { main?: { App?: { OpenYandexVerification?: () => Promise<void> } } };
      };
      if (host.CryonAndroid?.openYandexVerification) host.CryonAndroid.openYandexVerification();
      else if (host.go?.main?.App?.OpenYandexVerification)
        await host.go.main.App.OpenYandexVerification();
      else throw new Error("Встроенное окно недоступно на этой платформе");
    } catch (error) {
      setDeviceError(
        error instanceof Error ? error.message : "Не удалось открыть страницу Яндекса",
      );
    }
  };

  const copyDeviceCode = async (code: string) => {
    try {
      const android = (
        window as Window & { CryonAndroid?: { copyYandexCode?: (value: string) => void } }
      ).CryonAndroid;
      if (android?.copyYandexCode) android.copyYandexCode(code);
      else if (navigator.clipboard) await navigator.clipboard.writeText(code);
      else throw new Error("Буфер обмена недоступен");
    } catch {
      setDeviceError("Не удалось скопировать код; запишите его перед открытием Яндекса.");
    }
  };

  useEffect(() => {
    if (!deviceLogin) return;
    let cancelled = false;
    let timer = 0;
    const controller = new AbortController();
    let interval = Math.max(5, deviceLogin.interval) * 1000;
    const endAt = Date.now() + deviceLogin.expiresIn * 1000;
    const poll = async () => {
      if (Date.now() >= endAt) {
        setDeviceLogin(null);
        setDeviceError("Срок действия кода истёк. Получите новый код.");
        return;
      }
      try {
        const response = await fetch(apiV1BaseUrl() + "/v1/auth/yandex/device/poll", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: "{}",
          signal: controller.signal,
        });
        const result = (await response.json()) as {
          connected?: boolean;
          slowDown?: boolean;
          error?: string;
        };
        if (cancelled) return;
        if (!response.ok) throw new Error(result.error || "Не удалось проверить подтверждение");
        if (result.connected) {
          setConnected(true);
          setDeviceLogin(null);
          setDeviceError("");
          return;
        }
        if (result.slowDown) interval += 5000;
        setDeviceError("");
      } catch (error) {
        if (!cancelled)
          setDeviceError(error instanceof Error ? error.message : "Нет связи с Яндексом");
      }
      if (!cancelled) timer = window.setTimeout(() => void poll(), interval);
    };
    timer = window.setTimeout(() => void poll(), interval);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [deviceLogin]);

  useEffect(() => {
    let cancelled = false;
    void yandexTokenConnected().then((v) => {
      if (!cancelled) setConnected(v);
    });
    // Токен может быть применён из другого места — обновляем статус по событию.
    const off = onYandexConnected(() => {
      setConnected(true);
      setAwaitingPaste(false);
    });
    return () => {
      cancelled = true;
      off();
    };
  }, []);

  const loginViaBrowser = async () => {
    // Официальный OAuth не даёт localhost-redirect, поэтому вход идёт через
    // страницу-помощник: открываем её и раскрываем поле для вставки токена.
    await startYandexLogin();
    setAwaitingPaste(true);
  };

  const save = async () => {
    setSaving(true);
    try {
      await setYandexToken(token.trim());
      setConnected(await yandexTokenConnected());
      setToken("");
      setAwaitingPaste(false);
    } finally {
      setSaving(false);
    }
  };

  const pasteFromClipboard = async () => {
    let value = "";
    try {
      value = await navigator.clipboard.readText();
    } catch {
      const bridge = (window as Window & { CryonAndroid?: { readClipboard?: () => string } })
        .CryonAndroid;
      value = bridge?.readClipboard?.() ?? "";
    }
    if (value.trim()) {
      setToken(value.trim());
      setAwaitingPaste(true);
    }
  };

  const disconnect = async () => {
    setSaving(true);
    try {
      await setYandexToken("");
      setConnected(false);
      setToken("");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Section
      anchorRef={anchorRef}
      title="Yandex Music (необязательно)"
      description="Подключите Яндекс Музыку, подтвердив вход в окне Яндекса. Токен сохранится автоматически. Также можно ввести его вручную."
    >
      <div className="flex flex-col gap-3">
        <div className="flex items-center gap-2 text-xs">
          <span
            className={cn(
              "grid h-2.5 w-2.5 place-items-center rounded-full",
              connected ? "bg-emerald-400" : "bg-white/25",
            )}
          />
          <span className={connected ? "text-emerald-400" : "text-slate-400"}>
            {connected ? "Подключено" : "Не подключено (режим веб-поиска)"}
          </span>
        </div>

        <button
          type="button"
          onClick={() => void startDeviceLogin()}
          disabled={saving}
          className="rounded-xl bg-[#ffdb4d] px-4 py-2.5 text-sm font-semibold text-black disabled:opacity-40"
        >
          {saving ? "Получаем код…" : "Войти в Яндекс Музыку"}
        </button>
        {deviceLogin && (
          <div className="rounded-xl bg-white/[0.06] p-4 text-sm text-slate-300">
            <p>Откройте Яндекс, войдите в аккаунт и введите этот код:</p>
            <p className="my-3 select-all text-center font-mono text-2xl font-bold tracking-widest text-white">
              {deviceLogin.code}
            </p>
            <button
              type="button"
              onClick={() => void copyDeviceCode(deviceLogin.code)}
              className="mb-2 w-full rounded-xl bg-white/10 px-4 py-2 text-white"
            >
              Скопировать код
            </button>
            <button
              type="button"
              onClick={() => void openDeviceVerification()}
              className="w-full rounded-xl bg-white/10 px-4 py-2.5 font-semibold text-white"
            >
              Открыть подтверждение в Cryon
            </button>
            <p className="mt-2 text-xs text-slate-400">
              После подтверждения закройте окно Яндекса. Cryon подключит музыку автоматически.
            </p>
            <button
              type="button"
              onClick={() => setDeviceLogin(null)}
              className="mt-2 text-xs underline"
            >
              Отмена
            </button>
          </div>
        )}
        {deviceError && (
          <p role="alert" className="text-sm text-rose-400">
            {deviceError}
          </p>
        )}

        {/* Существующий способ остаётся запасным. */}
        <button
          onClick={loginViaBrowser}
          disabled={saving}
          className="flex items-center justify-center gap-2 rounded-xl bg-[#ffdb4d] px-4 py-2.5 text-sm font-semibold text-black transition-colors hover:bg-[#ffd11a] disabled:opacity-40"
        >
          {connected ? "Войти заново через браузер" : "Войти через браузер"}
        </button>

        {awaitingPaste && (
          <p className="text-xs text-slate-400">
            В браузере выберите «Получить токен в браузере», войдите в Яндекс, откройте страницу
            подтверждения и введите показанный код. Вернитесь на страницу токена, скопируйте его,
            затем вернитесь в Cryon и вставьте токен ниже.
          </p>
        )}

        {/* Ручной ввод токена — раскрыт после входа через браузер. */}
        <details open={awaitingPaste} className="rounded-xl bg-white/[0.05] px-3 py-2">
          <summary className="cursor-pointer text-sm text-slate-300">Ввести токен вручную</summary>
          <p className="mt-2 text-xs text-slate-400">
            OAuth-токен можно получить в веб-приложении MarshalX{" "}
            <a
              href="https://ym-token.marshal.dev/"
              target="_blank"
              rel="noreferrer"
              className="text-[#c084fc] underline underline-offset-2 hover:text-[#d8b4fe]"
            >
              ym-token.marshal.dev
            </a>{" "}
            или через проект yandex-music-token / yandex-music-api (см. документацию на GitHub).
          </p>
          <div className="mt-2 flex items-center gap-2">
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder={
                connected ? "Введите новый токен, чтобы заменить" : "Вставьте OAuth-токен"
              }
              className="flex-1 rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
              aria-label="OAuth-токен Yandex Music"
              autoComplete="off"
              spellCheck={false}
            />
            <button
              onClick={save}
              disabled={saving || token.trim().length === 0}
              className="rounded-lg bg-[#a855f7] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
            >
              {saving ? "Сохранение…" : "Сохранить"}
            </button>
            <button
              onClick={pasteFromClipboard}
              type="button"
              className="rounded-lg bg-white/10 px-3 py-2.5 text-xs font-medium text-slate-300 transition-colors hover:bg-white/15"
            >
              Вставить из буфера
            </button>
            {connected && (
              <button
                onClick={disconnect}
                disabled={saving}
                className="rounded-lg bg-white/10 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-white/15 disabled:opacity-40"
              >
                Отключить
              </button>
            )}
          </div>
        </details>
      </div>
    </Section>
  );
}

// LastFMSection — необязательный ключ Last.fm. Рекомендации работают и без него
// (бесключевой граф Deezer + кросс-источниковый подбор); ключ Last.fm лишь
// обогащает граф (числовая близость + жанровые теги) и включает 2-хоповые
// «Открытия недели». Без ключа движок остаётся онлайн через Deezer.
export function LastFMSection({ anchorRef }: SectionAnchorProps) {
  const [apiKey, setApiKey] = useState("");
  const [connected, setConnected] = useState(false);
  const [saving, setSaving] = useState(false);
  const queryClient = useQueryClient();

  useEffect(() => {
    let cancelled = false;
    void lastfmConnected().then((v) => {
      if (!cancelled) setConnected(v);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  // После смены ключа кеш подборок на главной устаревает (там мог осесть
  // офлайн-результат) — сбрасываем его, чтобы рекомендации перестроились сразу.
  const invalidateReco = () => {
    queryClient.invalidateQueries({ queryKey: ["recommendations"] });
    queryClient.invalidateQueries({ queryKey: ["autoMix"] });
    queryClient.invalidateQueries({ queryKey: ["newReleases"] });
  };

  const save = async () => {
    setSaving(true);
    try {
      await setLastFMKey(apiKey.trim());
      setConnected(await lastfmConnected());
      setApiKey("");
      invalidateReco();
    } finally {
      setSaving(false);
    }
  };

  const disconnect = async () => {
    setSaving(true);
    try {
      await setLastFMKey("");
      setConnected(false);
      setApiKey("");
      invalidateReco();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Section
      anchorRef={anchorRef}
      title="Last.fm (необязательно)"
      description="Рекомендации работают сразу, без ключей. Ключ Last.fm — необязательное улучшение: добавляет числовую близость артистов и жанровые теги, а также включает 2-хоповые «Открытия недели». Без него граф похожести берётся из Deezer (бесключево)."
    >
      <div className="flex flex-col gap-3">
        <div className="flex items-center gap-2 text-xs">
          <span
            className={cn(
              "grid h-2.5 w-2.5 place-items-center rounded-full",
              connected ? "bg-emerald-400" : "bg-white/25",
            )}
          />
          <span className={connected ? "text-emerald-400" : "text-slate-400"}>
            {connected ? "Подключено" : "Не подключено (только офлайн-подборки)"}
          </span>
        </div>

        <p className="text-xs text-slate-400">
          Бесплатный API-ключ выдаётся на{" "}
          <a
            href="https://www.last.fm/api/account/create"
            target="_blank"
            rel="noreferrer"
            className="text-[#c084fc] underline underline-offset-2 hover:text-[#d8b4fe]"
          >
            last.fm/api/account/create
          </a>
          . Скопируйте значение API key и вставьте его ниже.
        </p>

        <div className="flex items-center gap-2">
          <input
            type="password"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={
              connected ? "Введите новый ключ, чтобы заменить" : "Вставьте API key Last.fm"
            }
            className="flex-1 rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
            aria-label="API-ключ Last.fm"
            autoComplete="off"
            spellCheck={false}
          />
          <button
            onClick={save}
            disabled={saving || apiKey.trim().length === 0}
            className="rounded-lg bg-[#a855f7] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
          >
            {saving ? "Сохранение…" : "Сохранить"}
          </button>
          {connected && (
            <button
              onClick={disconnect}
              disabled={saving}
              className="rounded-lg bg-white/10 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-white/15 disabled:opacity-40"
            >
              Отключить
            </button>
          )}
        </div>
      </div>
    </Section>
  );
}

// ConnectedBadge — унифицированный индикатор «подключено/нет» для секций
// учётных данных. accentWhenOff помечает случаи, когда без ключа источник всё
// равно работает (жёлтый), а не выключен (серый).
function ConnectedBadge({
  connected,
  onText,
  offText,
}: {
  connected: boolean;
  onText: string;
  offText: string;
}) {
  return (
    <div className="flex items-center gap-2 text-xs">
      <span
        className={cn(
          "grid h-2.5 w-2.5 place-items-center rounded-full",
          connected ? "bg-emerald-400" : "bg-white/25",
        )}
      />
      <span className={connected ? "text-emerald-400" : "text-slate-400"}>
        {connected ? onText : offText}
      </span>
    </div>
  );
}

// SpotifySection — ввод client_id/secret Spotify. С ключами доступен
// официальный Web API (поиск с метаданными и «Радар новинок»); без них Spotify
// работает через веб-поиск с внешними ссылками.
export function SpotifySection({ anchorRef }: SectionAnchorProps) {
  const [clientId, setClientId] = useState("");
  const [clientSecret, setClientSecret] = useState("");
  const [connected, setConnected] = useState(false);
  const [saving, setSaving] = useState(false);
  const queryClient = useQueryClient();

  useEffect(() => {
    let cancelled = false;
    void spotifyConnected().then((v) => {
      if (!cancelled) setConnected(v);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  // Подключение Spotify включает «Радар новинок» — сбрасываем кэш подборок.
  const invalidateReco = () => {
    queryClient.invalidateQueries({ queryKey: ["newReleases"] });
    queryClient.invalidateQueries({ queryKey: ["sourceStatus"] });
  };

  const save = async () => {
    setSaving(true);
    try {
      await setSpotifyCredentials(clientId.trim(), clientSecret.trim());
      setConnected(await spotifyConnected());
      setClientId("");
      setClientSecret("");
      invalidateReco();
    } finally {
      setSaving(false);
    }
  };

  const disconnect = async () => {
    setSaving(true);
    try {
      await setSpotifyCredentials("", "");
      setConnected(false);
      setClientId("");
      setClientSecret("");
      invalidateReco();
    } finally {
      setSaving(false);
    }
  };

  const canSave = clientId.trim().length > 0 && clientSecret.trim().length > 0;

  return (
    <Section
      anchorRef={anchorRef}
      title="Spotify"
      description="Ключи client_id и client_secret включают поиск через официальное Web API и «Радар новинок». Треки Spotify защищены DRM, поэтому играются во внешнем приложении. Без ключей Spotify работает через веб-поиск."
    >
      <div className="flex flex-col gap-3">
        <ConnectedBadge
          connected={connected}
          onText="Подключено (официальное API)"
          offText="Не подключено (веб-поиск)"
        />

        <p className="text-xs text-slate-400">
          Создайте приложение в{" "}
          <a
            href="https://developer.spotify.com/dashboard"
            target="_blank"
            rel="noreferrer"
            className="text-[#c084fc] underline underline-offset-2 hover:text-[#d8b4fe]"
          >
            панели разработчика Spotify
          </a>
          , затем скопируйте Client ID и Client secret ниже.
        </p>

        <div className="flex flex-col gap-2">
          <input
            type="text"
            value={clientId}
            onChange={(e) => setClientId(e.target.value)}
            placeholder={connected ? "Введите новый Client ID, чтобы заменить" : "Client ID"}
            className="rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
            aria-label="Client ID Spotify"
            autoComplete="off"
            spellCheck={false}
          />
          <div className="flex items-center gap-2">
            <input
              type="password"
              value={clientSecret}
              onChange={(e) => setClientSecret(e.target.value)}
              placeholder={connected ? "Введите новый Client secret" : "Client secret"}
              className="flex-1 rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
              aria-label="Client secret Spotify"
              autoComplete="off"
              spellCheck={false}
            />
            <button
              onClick={save}
              disabled={saving || !canSave}
              className="rounded-lg bg-[#a855f7] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
            >
              {saving ? "Сохранение…" : "Сохранить"}
            </button>
            {connected && (
              <button
                onClick={disconnect}
                disabled={saving}
                className="rounded-lg bg-white/10 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-white/15 disabled:opacity-40"
              >
                Отключить
              </button>
            )}
          </div>
        </div>
      </div>
    </Section>
  );
}

// SoundCloudSection — ручной ввод client_id SoundCloud. Необязателен: client_id
// определяется автоматически со страниц сервиса, — но заданный вручную надёжнее.
export function SoundCloudSection({ anchorRef }: SectionAnchorProps) {
  const [clientId, setClientId] = useState("");
  const [connected, setConnected] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void soundcloudConnected().then((v) => {
      if (!cancelled) setConnected(v);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  const save = async () => {
    setSaving(true);
    try {
      await setSoundCloudClientID(clientId.trim());
      setConnected(await soundcloudConnected());
      setClientId("");
    } finally {
      setSaving(false);
    }
  };

  const disconnect = async () => {
    setSaving(true);
    try {
      await setSoundCloudClientID("");
      setConnected(false);
      setClientId("");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Section
      anchorRef={anchorRef}
      title="SoundCloud"
      description="client_id необязателен: SoundCloud работает и без него — ключ определяется автоматически. Заданный вручную client_id надёжнее, если автоопределение перестало срабатывать."
    >
      <div className="flex flex-col gap-3">
        <ConnectedBadge
          connected={connected}
          onText="Задан вручную"
          offText="Автоопределение (работает без ключа)"
        />

        <p className="text-xs text-slate-400">
          client_id можно найти в запросах на{" "}
          <a
            href="https://soundcloud.com/"
            target="_blank"
            rel="noreferrer"
            className="text-[#c084fc] underline underline-offset-2 hover:text-[#d8b4fe]"
          >
            soundcloud.com
          </a>{" "}
          через инструменты разработчика (параметр client_id в URL к api-v2).
        </p>

        <div className="flex items-center gap-2">
          <input
            type="password"
            value={clientId}
            onChange={(e) => setClientId(e.target.value)}
            placeholder={
              connected ? "Введите новый client_id, чтобы заменить" : "Вставьте client_id"
            }
            className="flex-1 rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
            aria-label="client_id SoundCloud"
            autoComplete="off"
            spellCheck={false}
          />
          <button
            onClick={save}
            disabled={saving || clientId.trim().length === 0}
            className="rounded-lg bg-[#a855f7] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
          >
            {saving ? "Сохранение…" : "Сохранить"}
          </button>
          {connected && (
            <button
              onClick={disconnect}
              disabled={saving}
              className="rounded-lg bg-white/10 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-white/15 disabled:opacity-40"
            >
              Сбросить
            </button>
          )}
        </div>
      </div>
    </Section>
  );
}

// YouTubeSection — необязательный ключ YouTube Data API. Поиск работает и без
// него (через Bing и парсинг страниц), с ключом выдача стабильнее.
export function YouTubeSection({ anchorRef }: SectionAnchorProps) {
  const [apiKey, setApiKey] = useState("");
  const [connected, setConnected] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void youtubeConnected().then((v) => {
      if (!cancelled) setConnected(v);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  const save = async () => {
    setSaving(true);
    try {
      await setYouTubeAPIKey(apiKey.trim());
      setConnected(await youtubeConnected());
      setApiKey("");
    } finally {
      setSaving(false);
    }
  };

  const disconnect = async () => {
    setSaving(true);
    try {
      await setYouTubeAPIKey("");
      setConnected(false);
      setApiKey("");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Section
      anchorRef={anchorRef}
      title="YouTube"
      description="API-ключ необязателен: YouTube работает без него — поиск идёт через веб. Ключ YouTube Data API делает выдачу стабильнее при частых запросах."
    >
      <div className="flex flex-col gap-3">
        <ConnectedBadge
          connected={connected}
          onText="Ключ задан"
          offText="Без ключа (работает через веб-поиск)"
        />

        <p className="text-xs text-slate-400">
          Ключ создаётся в{" "}
          <a
            href="https://console.cloud.google.com/apis/credentials"
            target="_blank"
            rel="noreferrer"
            className="text-[#c084fc] underline underline-offset-2 hover:text-[#d8b4fe]"
          >
            Google Cloud Console
          </a>{" "}
          после включения YouTube Data API v3.
        </p>

        <div className="flex items-center gap-2">
          <input
            type="password"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={
              connected ? "Введите новый ключ, чтобы заменить" : "Вставьте API-ключ YouTube Data"
            }
            className="flex-1 rounded-xl bg-white/[0.05] px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.09]"
            aria-label="API-ключ YouTube Data"
            autoComplete="off"
            spellCheck={false}
          />
          <button
            onClick={save}
            disabled={saving || apiKey.trim().length === 0}
            className="rounded-lg bg-[#a855f7] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#9333ea] disabled:opacity-40"
          >
            {saving ? "Сохранение…" : "Сохранить"}
          </button>
          {connected && (
            <button
              onClick={disconnect}
              disabled={saving}
              className="rounded-lg bg-white/10 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-white/15 disabled:opacity-40"
            >
              Сбросить
            </button>
          )}
        </div>
      </div>
    </Section>
  );
}

// ResetDataSection — полный сброс пользовательских данных к «чистому аккаунту».
// Удаляет историю, избранное, плейлисты, локальную библиотеку, настройки,
// токены источников и кэш рекомендаций. Полезно перед передачей приложения
// другому пользователю. NOTE: добавлено koda.
