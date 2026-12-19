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

export function UpdateSection() {
  const [state, setState] = useState<"idle" | "checking" | "downloading">("idle");
  const [message, setMessage] = useState("");
  const [release, setRelease] = useState<{
    available?: boolean;
    latest?: string;
    notesUrl?: string;
  } | null>(null);
  const android = hasNativeAndroidPlayer();

  const check = async () => {
    setState("checking");
    setMessage("");
    try {
      const response = await fetch(apiV1BaseUrl() + "/v1/system/update");
      const body = (await response.json()) as {
        available?: boolean;
        latest?: string;
        notesUrl?: string;
        error?: string;
      };
      if (!response.ok) throw new Error(body.error || "Не удалось проверить обновления");
      setRelease(body);
      setMessage(
        body.available ? `Доступна версия ${body.latest}` : "Установлена последняя версия",
      );
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Не удалось проверить обновления");
    } finally {
      setState("idle");
    }
  };

  const install = async () => {
    setState("downloading");
    setMessage("Загружаем обновление и проверяем файл…");
    if (android && window.CryonAndroid?.installUpdate) {
      window.CryonAndroid.installUpdate();
      return;
    }
    try {
      const app = window as unknown as {
        go?: { main?: { App?: { InstallUpdate?: () => Promise<void> } } };
        runtime?: { Quit?: () => void };
      };
      if (!app.go?.main?.App?.InstallUpdate || !app.runtime?.Quit)
        throw new Error("Установка обновления в этой версии недоступна");
      await app.go.main.App.InstallUpdate();
      app.runtime.Quit();
    } catch (error) {
      setState("idle");
      setMessage(error instanceof Error ? error.message : "Не удалось установить обновление");
    }
  };

  useEffect(() => {
    const handler = (event: Event) => {
      const error = (event as CustomEvent<string>).detail;
      setState("idle");
      setMessage(error || "Файл готов. Подтвердите установку в системном окне Android.");
    };
    window.addEventListener("cryon:update-result", handler);
    return () => window.removeEventListener("cryon:update-result", handler);
  }, []);

  return (
    <Section
      title="Обновления"
      description="Cryon проверяет официальный GitHub-релиз и загружает подходящий файл. Ваши избранные, настройки и история сохраняются."
    >
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={check}
          disabled={state !== "idle"}
          className="rounded-xl bg-white/10 px-4 py-2 text-sm text-slate-200 hover:bg-white/15 disabled:opacity-50"
        >
          {state === "checking" ? "Проверяем…" : "Проверить обновления"}
        </button>
        {release?.available && (
          <button
            type="button"
            onClick={() => void install()}
            disabled={state !== "idle"}
            className="rounded-xl bg-[#a855f7] px-4 py-2 text-sm font-medium text-white hover:bg-[#9333ea] disabled:opacity-50"
          >
            {state === "downloading" ? "Загружаем…" : "Установить"}
          </button>
        )}
        {release?.notesUrl && (
          <a
            href={release.notesUrl}
            target="_blank"
            rel="noreferrer"
            className="text-sm text-[#c084fc] hover:text-white"
          >
            Открыть релиз
          </a>
        )}
      </div>
      {message && <p className="mt-3 text-sm text-slate-400">{message}</p>}
      {!android && (
        <p className="mt-3 text-xs text-slate-500">
          Для Windows загрузка и перезапуск выполняются автоматически после выбора установки.
        </p>
      )}
    </Section>
  );
}
export function relativeTime(iso: string): string {
  const minutes = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 60_000));
  if (minutes < 1) return "только что";
  if (minutes < 60) return String(minutes) + " мин назад";
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return String(hours) + " ч назад";
  return new Date(iso).toLocaleDateString("ru-RU", { day: "numeric", month: "short" });
}

/**
 * Адрес десктоп-приложения Cryon в локальной сети (для телефона). Сохраняется в
 * localStorage; после сохранения приложение перезапускается, и HTTP-мост
 * (httpBridge) переустанавливается на новый адрес — весь остальной код работает
 * как на десктопе. На самом десктопе секция не показывается: там нативный Wails.
 */
export function ResetDataSection() {
  const [confirming, setConfirming] = useState(false);
  const [done, setDone] = useState(false);
  const queryClient = useQueryClient();

  const resetMutation = useMutation({
    mutationFn: resetAllData,
    onSuccess: () => {
      // Инвалидируем все запросы, чтобы экраны перерисовались пустыми.
      queryClient.invalidateQueries();
      setConfirming(false);
      setDone(true);
      setTimeout(() => setDone(false), 4000);
    },
  });

  return (
    <Section
      title="Сброс данных"
      description="Полностью очищает историю, избранное, плейлисты, локальную библиотеку, настройки и токены. Приложение вернётся к состоянию «чистого аккаунта». Действие необратимо."
    >
      <div className="flex flex-col gap-3">
        {done && (
          <div className="rounded-xl border border-emerald-400/30 bg-emerald-400/10 px-3 py-2 text-sm text-emerald-300">
            Все данные очищены. Приложение сброшено к чистому состоянию.
          </div>
        )}
        {!confirming ? (
          <button
            onClick={() => setConfirming(true)}
            className="flex w-fit items-center gap-2 rounded-xl border border-red-400/30 bg-red-400/10 px-4 py-2.5 text-sm font-medium text-red-300 transition-colors hover:bg-red-400/20"
          >
            Сбросить все данные
          </button>
        ) : (
          <div className="flex flex-wrap items-center gap-3 rounded-xl border border-red-400/30 bg-red-400/10 px-4 py-3">
            <span className="text-sm text-red-200">Точно удалить все данные? Это необратимо.</span>
            <button
              onClick={() => resetMutation.mutate()}
              disabled={resetMutation.isPending}
              className="rounded-lg bg-red-500 px-4 py-2 text-sm font-semibold text-white transition-colors hover:bg-red-600 disabled:opacity-50"
            >
              {resetMutation.isPending ? "Сброс…" : "Да, удалить всё"}
            </button>
            <button
              onClick={() => setConfirming(false)}
              disabled={resetMutation.isPending}
              className="rounded-lg bg-white/10 px-4 py-2 text-sm font-medium text-slate-200 transition-colors hover:bg-white/15 disabled:opacity-50"
            >
              Отмена
            </button>
          </div>
        )}
      </div>
    </Section>
  );
}
