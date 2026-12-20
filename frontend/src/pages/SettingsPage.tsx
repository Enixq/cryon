import { Section, Toggle, SettingsDisclosure } from "./settings/SettingsControls";
import { UpdateSection, ResetDataSection, relativeTime } from "./settings/AppSettings";
import { AccountConnectionsSection } from "./settings/AccountConnectionsSection";
import { ImportFavoritesSection } from "./settings/ImportFavoritesSection";
import {
  YandexTokenSection,
  LastFMSection,
  SpotifySection,
  SoundCloudSection,
  YouTubeSection,
} from "./settings/SourceConnections";
import { MusicSourcesSettings } from "../shared/ui/MusicSourcesSettings";
import { MusicDiscoveryDiagnostics } from "../shared/ui/MusicDiscoveryDiagnostics";
import { IntegrationDiagnostics } from "../shared/ui/IntegrationDiagnostics";
import {
  CircleHelp,
  Download,
  FolderOpen,
  RefreshCw,
  SlidersHorizontal,
  Trash2,
  ChevronDown,
  ChevronUp,
  ChevronRight,
  UserRound,
} from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { SOURCES, sourceName } from "../shared/sources";
import { cn } from "../shared/lib/cn";
import { formatDuration } from "../shared/lib/format";
import type { SourceId } from "../shared/types";
import { ServiceIcon } from "../shared/ui/ServiceIcon";
import { VKWebConnection } from "../shared/ui/VKWebConnection";
import { RecommendationSettings } from "../shared/ui/RecommendationSettings";
import { IntelligenceSettings } from "../shared/ui/IntelligenceSettings";
import { IntegrationSettings } from './settings/IntegrationSettings';
import { SettingsCatalog, SettingsPanelHeader } from "./settings/SettingsNavigation";
import {
  findSettingsCategory,
  LEGACY_SECTION_TO_CATEGORY,
  type SettingsCategoryId,
} from "./settings/settingsCatalog";
import { useUiStore } from "../store/uiStore";
import { usePlaybackSettingsStore } from "../store/playbackSettingsStore";
import { usePlaybackDiagnosticsStore } from "../store/playbackDiagnosticsStore";
import {
  addLocalFolder,
  getSetting,
  listLocalFolders,
  listSourceStatus,
  onSourceStatusChanged,
  pickMusicFolder,
  scanDeviceMusic,
  removeLocalFolder,
  setSetting,
  validateSource,
} from "../shared/api/client";
import {
  hasApiV1Runtime,
  playbackPreferencesV1,
  setPlaybackPreferencesV1,
  type PlaybackPreferencesV1,
} from "../shared/api/v1";
import { hasNativeAndroidPlayer } from "../shared/lib/nativeAndroidPlayer";

const KEY_HIGH_QUALITY = "playback.highQuality";
const DEFAULT_PLAYBACK_PREFERENCES: PlaybackPreferencesV1 = {
  preferLocal: false,
  preferExplicit: false,
  officialOnly: false,
  sourcePriority: {},
};
const PLAYBACK_SOURCE_ORDER: SourceId[] = ["soundcloud", "youtube", "local", "yandex", "vk"];
const VALIDATABLE_SOURCE_IDS: SourceId[] = ["yandex", "spotify", "youtube"];

export function SettingsPage() {
  const [params, setParams] = useSearchParams();
  const oldSection = params.get("section");
  const requestedCategory =
    params.get("category") || (oldSection ? LEGACY_SECTION_TO_CATEGORY[oldSection] : null);
  const legacyImport = requestedCategory === "connections" && params.get("panel") === "imports";
  const activeCategory = findSettingsCategory(legacyImport ? "music" : requestedCategory);
  const panel = legacyImport ? "collection" : params.get("panel");
  const service =
    params.get("service") || (panel && panel.startsWith("service-") ? panel.slice(8) : null);
  const selectCategory = (category: SettingsCategoryId) => setParams({ category });
  const selectPanel = (category: SettingsCategoryId, nextPanel: string) =>
    setParams({ category, panel: nextPanel });
  const chooseService = (id: SourceId) =>
    setParams(
      service === id ? { category: "connections" } : { category: "connections", service: id },
    );

  useEffect(() => {
    if (!panel) return;
    const group = document.getElementById("settings-" + panel);
    group?.scrollIntoView?.({ block: "start", behavior: "smooth" });
  }, [panel, activeCategory?.id]);

  const crossfade = usePlaybackSettingsStore((s) => s.crossfade);
  const setCrossfade = usePlaybackSettingsStore((s) => s.setCrossfade);
  const normalizeVolume = usePlaybackSettingsStore((s) => s.normalizeVolume);
  const setNormalizeVolume = usePlaybackSettingsStore((s) => s.setNormalizeVolume);
  const [highQuality, setHighQuality] = useState(true);
  // Пока настройки не загружены из хранилища, не пишем их обратно (чтобы не
  // затереть сохранённые значения дефолтами при первом рендере).
  const [loaded, setLoaded] = useState(false);
  const queryClient = useQueryClient();
  const setEqualizerOpen = useUiStore((s) => s.setEqualizerOpen);
  const playbackDiagnostics = usePlaybackDiagnosticsStore((s) => s.items);
  const clearPlaybackDiagnostics = usePlaybackDiagnosticsStore((s) => s.clear);
  const exportPlaybackDiagnostics = () => {
    const report = {
      exportedAt: new Date().toISOString(),
      events: playbackDiagnostics.map(
        ({
          kind,
          title,
          artist,
          fromSource,
          toSource,
          positionSeconds,
          createdAt,
          fallbackSearchMs,
          startupMs,
        }) => ({
          kind,
          title,
          artist,
          fromSource,
          toSource,
          positionSeconds,
          createdAt,
          fallbackSearchMs,
          startupMs,
        }),
      ),
    };
    const reportJson = JSON.stringify(report, null, 2);
    if (window.CryonAndroid?.savePlaybackReport) {
      window.CryonAndroid.savePlaybackReport(reportJson);
      return;
    }
    const url = URL.createObjectURL(new Blob([reportJson], { type: "application/json" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "cryon-playback-report.json";
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const { data: playbackPreferences = DEFAULT_PLAYBACK_PREFERENCES } = useQuery({
    queryKey: ["playbackPreferences"],
    queryFn: () =>
      hasApiV1Runtime() ? playbackPreferencesV1() : Promise.resolve(DEFAULT_PLAYBACK_PREFERENCES),
  });
  const playbackPreferencesMutation = useMutation({
    mutationFn: setPlaybackPreferencesV1,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["playbackPreferences"] }),
  });
  const orderedPlaybackSources = [...PLAYBACK_SOURCE_ORDER].sort(
    (left, right) =>
      (playbackPreferences.sourcePriority[right] ?? 0) -
      (playbackPreferences.sourcePriority[left] ?? 0),
  );
  const movePlaybackSource = (source: SourceId, direction: -1 | 1) => {
    const index = orderedPlaybackSources.indexOf(source);
    const nextIndex = index + direction;
    if (index < 0 || nextIndex < 0 || nextIndex >= orderedPlaybackSources.length) return;
    const next = [...orderedPlaybackSources];
    [next[index], next[nextIndex]] = [next[nextIndex], next[index]];
    playbackPreferencesMutation.mutate({
      ...playbackPreferences,
      sourcePriority: Object.fromEntries(
        next.map((id, position) => [id, (next.length - position) * 10]),
      ),
    });
  };

  const { data: folders = [] } = useQuery({
    queryKey: ["localFolders"],
    queryFn: listLocalFolders,
  });

  const {
    data: services = [],
    isLoading: servicesLoading = false,
    refetch: refetchSourceStatus,
  } = useQuery({
    queryKey: ["sourceStatus"],
    queryFn: listSourceStatus,
    staleTime: 5 * 60 * 1000,
  });

  useEffect(() => {
    const off = onSourceStatusChanged(() => {
      queryClient.invalidateQueries({ queryKey: ["sourceStatus"] });
      refetchSourceStatus();
    });
    return off;
  }, [queryClient, refetchSourceStatus]);

  // Загрузка сохранённых настроек при монтировании. Плавный переход и
  // нормализация гидратируются в сторе (при старте приложения), здесь грузим
  // только «высокое качество» — оно остаётся локальным состоянием экрана.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      const hq = await getSetting(KEY_HIGH_QUALITY);
      if (cancelled) return;
      if (hq) setHighQuality(hq === "1");
      setLoaded(true);
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // Персист «высокого качества» при изменении (после первичной загрузки).
  // Плавный переход и нормализация персистятся самим стором в его сеттерах.
  useEffect(() => {
    if (!loaded) return;
    void setSetting(KEY_HIGH_QUALITY, highQuality ? "1" : "0");
  }, [highQuality, loaded]);

  const refreshLocal = () => {
    queryClient.invalidateQueries({ queryKey: ["localFolders"] });
    queryClient.invalidateQueries({ queryKey: ["localTracks"] });
  };

  const scanDeviceMutation = useMutation({
    mutationFn: async () => {
      const path = await scanDeviceMusic();
      if (!path) return null;
      return addLocalFolder(path);
    },
    onSuccess: refreshLocal,
  });

  const addFolderMutation = useMutation({
    mutationFn: async () => {
      const path = await pickMusicFolder();
      if (!path) return null;
      return addLocalFolder(path);
    },
    onSuccess: refreshLocal,
  });

  const removeFolderMutation = useMutation({
    mutationFn: (path: string) => removeLocalFolder(path),
    onSuccess: refreshLocal,
  });

  const validateSourceMutation = useMutation({
    mutationFn: validateSource,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["sourceStatus"] }),
  });

  if (!activeCategory)
    return <SettingsCatalog onSelectCategory={selectCategory} onSelectPanel={selectPanel} />;

  const group = (id: string, children: React.ReactNode) => (
    <div id={"settings-" + id} className="flex scroll-mt-5 flex-col gap-4">
      {children}
    </div>
  );

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5 py-2">
      <SettingsPanelHeader
        category={activeCategory}
        title={activeCategory.title}
        description={activeCategory.description}
        onBack={() => setParams({})}
        onSelectCategory={selectCategory}
      />

      {activeCategory.id === "music" && (
        <>
          {group(
            "library",
            <Section
              title="Локальная библиотека"
              description="Добавьте папки с музыкой на этом устройстве."
            >
              <div className="flex flex-col gap-2">
                {folders.map((f) => (
                  <div key={f} className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3">
                    <FolderOpen size={18} className="text-slate-400" />
                    <span className="flex-1 truncate font-mono text-sm text-slate-300">{f}</span>
                    <button
                      onClick={() => removeFolderMutation.mutate(f)}
                      className="text-sm text-slate-400 transition-colors hover:text-white"
                    >
                      Удалить
                    </button>
                  </div>
                ))}
                {hasNativeAndroidPlayer() && (
                  <button
                    onClick={() => scanDeviceMutation.mutate()}
                    disabled={scanDeviceMutation.isPending}
                    className="flex items-center justify-center gap-2 rounded-xl border border-[#a855f7]/40 bg-[#a855f7]/10 py-3 text-sm text-[#d8b4fe] transition-colors hover:bg-[#a855f7]/20 disabled:opacity-50"
                  >
                    <RefreshCw size={16} />
                    {scanDeviceMutation.isPending
                      ? "\u0421\u043a\u0430\u043d\u0438\u0440\u043e\u0432\u0430\u043d\u0438\u0435\u2026"
                      : "\u0421\u043a\u0430\u043d\u0438\u0440\u043e\u0432\u0430\u0442\u044c \u043c\u0443\u0437\u044b\u043a\u0443 \u043d\u0430 \u0442\u0435\u043b\u0435\u0444\u043e\u043d\u0435"}
                  </button>
                )}
                <button
                  onClick={() => addFolderMutation.mutate()}
                  disabled={addFolderMutation.isPending}
                  className="flex items-center justify-center gap-2 rounded-xl border border-dashed border-white/15 py-3 text-sm text-slate-400 transition-colors hover:border-white/30 hover:text-white disabled:opacity-50"
                >
                  <FolderOpen size={16} />
                  {addFolderMutation.isPending ? "Сканирование…" : "Добавить папку"}
                </button>
              </div>
            </Section>,
          )}
          {group(
            "sources",
            <>
              <Section
                title="Где искать и слушать музыку"
                description="Выберите сервисы, в которых Cryon ищет треки и откуда их воспроизводит."
              >
                <MusicSourcesSettings mode="services" />
                <button
                  onClick={() => selectCategory("connections")}
                  className="self-start text-sm text-[var(--app-accent)] hover:underline"
                >
                  Управлять подключениями
                </button>
              </Section>
              <Section
                title="Выбор записи"
                description="Если трек найден в нескольких сервисах, Cryon учитывает эти предпочтения."
              >
                <Toggle
                  label="Предпочитать музыку с устройства"
                  description="Не использовать интернет, если трек уже есть в вашей библиотеке."
                  checked={playbackPreferences.preferLocal}
                  onChange={(preferLocal) =>
                    playbackPreferencesMutation.mutate({ ...playbackPreferences, preferLocal })
                  }
                />
                <SettingsDisclosure
                  title="Порядок сервисов"
                  description="Какой сервис проверять первым"
                  defaultOpen={panel === "sources"}
                >
                  <div className="flex flex-col divide-y divide-white/[0.06]">
                    {orderedPlaybackSources.map((source, index) => (
                      <div key={source} className="flex items-center gap-3 py-2">
                        <span className="w-5 text-center text-xs text-slate-500">{index + 1}</span>
                        <ServiceIcon id={source} size={28} badge />
                        <span className="flex-1 text-sm text-white">{SOURCES[source].name}</span>
                        <button
                          type="button"
                          onClick={() => movePlaybackSource(source, -1)}
                          disabled={index === 0 || playbackPreferencesMutation.isPending}
                          className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 hover:bg-white/10 disabled:opacity-30"
                          aria-label={"Поднять приоритет " + SOURCES[source].name}
                        >
                          <ChevronUp size={16} />
                        </button>
                        <button
                          type="button"
                          onClick={() => movePlaybackSource(source, 1)}
                          disabled={
                            index === orderedPlaybackSources.length - 1 ||
                            playbackPreferencesMutation.isPending
                          }
                          className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 hover:bg-white/10 disabled:opacity-30"
                          aria-label={"Понизить приоритет " + SOURCES[source].name}
                        >
                          <ChevronDown size={16} />
                        </button>
                      </div>
                    ))}
                  </div>
                </SettingsDisclosure>
                <SettingsDisclosure
                  title="Версии треков"
                  description="Оригиналы, ремиксы, концертные версии и контент 18+"
                  defaultOpen={panel === "versions"}
                >
                  <div id="settings-versions">
                    <MusicSourcesSettings mode="versions" />
                  </div>
                </SettingsDisclosure>
              </Section>
            </>,
          )}
          {group(
            "collection",
            <SettingsDisclosure
              title="Перенести любимые треки"
              description="Импорт из Яндекс Музыки, Spotify или файла выгрузки"
              defaultOpen={panel === "collection"}
            >
              <ImportFavoritesSection />
            </SettingsDisclosure>,
          )}
        </>
      )}

      {activeCategory.id === "connections" &&
        group(
          "services",
          <>
            <Section
              title="Музыкальные сервисы"
              description="Выберите сервис, чтобы войти в аккаунт или настроить его работу."
            >
              <div className="divide-y divide-white/[0.07]">
                {(["yandex", "spotify", "soundcloud", "youtube", "vk"] as SourceId[]).map((id) => {
                  const status = services.find((item) => item.id === id);
                  const expanded = service === id;
                  const meta = SOURCES[id];
                  const capabilities: Record<string, string> = {
                    yandex: "Поиск, воспроизведение, импорт избранного",
                    spotify: "Каталог, импорт избранного, открытие в Spotify",
                    soundcloud: "Поиск и воспроизведение",
                    youtube: "Поиск и воспроизведение",
                    vk: "Поиск и воспроизведение",
                  };
                  return (
                    <div key={id} id={"settings-service-" + id} className="scroll-mt-5">
                      <button
                        type="button"
                        aria-expanded={expanded}
                        onClick={() => chooseService(id)}
                        className="flex w-full items-center gap-3 rounded-lg py-4 text-left hover:bg-white/[0.025]"
                      >
                        <ServiceIcon id={id} size={40} badge />
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                            <span className="font-medium text-white">{meta.name}</span>
                            <span
                              className={cn(
                                "text-xs",
                                status?.connected ? "text-emerald-400" : "text-slate-400",
                              )}
                            >
                              {servicesLoading
                                ? "Проверка…"
                                : status?.connected
                                  ? "Доступен"
                                  : "Требует подключения"}
                            </span>
                          </div>
                          <div className="mt-1 text-xs text-slate-400">{capabilities[id]}</div>
                        </div>
                        <span className="text-xs text-[var(--app-accent)]">
                          {expanded ? "Свернуть" : status?.connected ? "Управление" : "Подключить"}
                        </span>
                        <ChevronRight
                          size={18}
                          className={cn(
                            "shrink-0 text-slate-400 transition-transform",
                            expanded && "rotate-90",
                          )}
                        />
                      </button>
                      {expanded && (
                        <div className="space-y-3 pb-4 pt-1">
                          {id === "yandex" && <YandexTokenSection />}
                          {id === "vk" && <VKWebConnection />}
                          {(id === "spotify" || id === "soundcloud" || id === "youtube") && (
                            <>
                              <AccountConnectionsSection service={id} />
                              <SettingsDisclosure
                                title="Дополнительные параметры поиска"
                                description="Ручная настройка ключей доступа, если поиск работает нестабильно"
                              >
                                {id === "spotify" && <SpotifySection />}
                                {id === "soundcloud" && <SoundCloudSection />}
                                {id === "youtube" && <YouTubeSection />}
                              </SettingsDisclosure>
                            </>
                          )}
                          {(id === "yandex" || id === "spotify") && (
                            <button
                              onClick={() => selectPanel("music", "collection")}
                              className="flex w-full items-center justify-between rounded-xl bg-white/[0.04] p-3 text-sm text-slate-200 hover:bg-white/[0.08]"
                            >
                              Перенести избранное в Cryon <ChevronRight size={16} />
                            </button>
                          )}
                          {VALIDATABLE_SOURCE_IDS.includes(id) && (
                            <button
                              type="button"
                              disabled={validateSourceMutation.isPending}
                              onClick={() => validateSourceMutation.mutate(id)}
                              className="flex items-center gap-2 text-sm text-slate-400 hover:text-white disabled:opacity-50"
                            >
                              <RefreshCw size={15} />{" "}
                              {validateSourceMutation.isPending
                                ? "Проверяем…"
                                : "Проверить работу сервиса"}
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </Section>
          </>,
        )}

      {activeCategory.id === "recommendations" && (
        <>
          {group("recommendations", <RecommendationSettings includeIntelligence={false} />)}
          {group(
            "intelligence",
            <SettingsDisclosure
              title="Cryon DJ и Intelligence"
              description="Персональный музыкальный помощник и его настройки"
              defaultOpen={panel === "intelligence"}
            >
              <IntelligenceSettings />
            </SettingsDisclosure>,
          )}
          {group(
            "integrations",
            <SettingsDisclosure
              title="ListenBrainz, MusicBrainz и AudioMuse"
              description="Подключение музыкальных интеграций без переменных окружения"
              defaultOpen={panel === "integrations"}
            >
              <IntegrationSettings />
            </SettingsDisclosure>,
          )}          {group(
            "lastfm",
            <SettingsDisclosure
              title="Дополнительные музыкальные рекомендации"
              description="Подключение Last.fm (необязательно)"
              defaultOpen={panel === "lastfm"}
            >
              <LastFMSection />
            </SettingsDisclosure>,
          )}
        </>
      )}

      {activeCategory.id === "sound" && (
        <>
          {group(
            "playback",
            <Section
              title="Воспроизведение"
              description="Поведение плеера при проигрывании музыки."
            >
              <div className="flex flex-col gap-1">
                <Toggle
                  label="Плавный переход между треками"
                  checked={crossfade}
                  onChange={setCrossfade}
                />
                <Toggle
                  label="Нормализация громкости"
                  checked={normalizeVolume}
                  onChange={setNormalizeVolume}
                />
                <Toggle
                  label="Высокое качество звука"
                  checked={highQuality}
                  onChange={setHighQuality}
                />
              </div>
            </Section>,
          )}

          {group(
            "equalizer",
            <Section
              title="Эквалайзер"
              description="Тонкая настройка звучания: 5 полос и готовые пресеты. Работает и для mpv, и для встроенного плеера."
            >
              <button
                type="button"
                onClick={() => setEqualizerOpen(true)}
                className="flex w-full items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/5 py-3 text-sm text-slate-200 transition-colors hover:border-[var(--app-accent)] hover:text-white"
              >
                <SlidersHorizontal size={17} /> Открыть эквалайзер
              </button>
            </Section>,
          )}
        </>
      )}

      {activeCategory.id === "appearance" &&
        group(
          "appearance",
          <Section title="Интерфейс" description="Оформление приложения.">
            <div className="flex flex-col gap-1">
              <div className="flex items-center justify-between rounded-xl bg-white/[0.05] p-3">
                <span className="text-white">Язык интерфейса</span>
                <span className="rounded-lg bg-white/10 px-3 py-1 text-sm text-slate-300">
                  Русский
                </span>
              </div>
              <div className="flex items-center justify-between rounded-xl bg-white/[0.05] p-3">
                <span className="text-white">Тема</span>
                <span className="rounded-lg bg-white/10 px-3 py-1 text-sm text-slate-300">
                  По обложке (неон)
                </span>
              </div>
            </div>
          </Section>,
        )}

      {activeCategory.id === "application" && (
        <>
          {group(
            "profile",
            <Section
              title="Ваш профиль"
              description="Управление аккаунтом Cryon и синхронизацией между устройствами."
            >
              <Link
                to="/profile"
                className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3 text-sm text-white hover:bg-white/[0.08]"
              >
                <UserRound size={20} className="text-[var(--app-accent)]" />
                <span className="flex-1">Открыть профиль и синхронизацию</span>
                <ChevronRight size={16} />
              </Link>
            </Section>,
          )}
          {group("general", <UpdateSection />)}
          {group(
            "data",
            <SettingsDisclosure
              title="Управление данными"
              description="Сброс локальной библиотеки и настроек"
              defaultOpen={panel === "data"}
            >
              <ResetDataSection />
            </SettingsDisclosure>,
          )}
        </>
      )}

      {activeCategory.id === "diagnostics" && (
        <>
          {group("system", <IntegrationDiagnostics />)}
          {group(
            "sources",
            <Section
              title="Состояние источников"
              description="Текущая готовность сервисов, из которых Cryon ищет и воспроизводит музыку."
            >
              <div className="flex flex-col gap-2">
                {services.map((service) => (
                  <div
                    key={service.id}
                    className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3"
                  >
                    <ServiceIcon id={service.id} size={30} badge />
                    <div className="min-w-0 flex-1">
                      <div className="text-sm font-medium text-white">
                        {SOURCES[service.id].name}
                      </div>
                      <div
                        className={
                          service.error
                            ? "truncate text-xs text-amber-300"
                            : "text-xs text-slate-400"
                        }
                      >
                        {service.error ||
                          (service.connected ? "Готов к работе" : "Требует настройки")}
                      </div>
                    </div>
                    <span
                      className={cn(
                        "h-2.5 w-2.5 shrink-0 rounded-full",
                        service.connected ? "bg-emerald-400" : "bg-slate-500",
                      )}
                    />
                  </div>
                ))}
              </div>
            </Section>,
          )}
          {group(
            "playback",
            <Section
              title="Переключения и ошибки"
              description="Последние события воспроизведения на этом устройстве."
            >
              {playbackDiagnostics.length === 0 ? (
                <p className="rounded-xl bg-white/[0.05] p-3 text-sm text-slate-400">
                  За последнее время проблем с воспроизведением не было.
                </p>
              ) : (
                <div className="flex flex-col gap-2">
                  <div className="flex items-center justify-end gap-2">
                    <button
                      type="button"
                      onClick={exportPlaybackDiagnostics}
                      className="inline-flex items-center gap-2 rounded-lg px-3 py-2 text-xs text-slate-300 transition-colors hover:bg-white/10 hover:text-white"
                    >
                      <Download size={16} /> Сохранить отчёт
                    </button>
                    <button
                      type="button"
                      onClick={clearPlaybackDiagnostics}
                      className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 transition-colors hover:bg-white/10 hover:text-white"
                      title="Очистить историю"
                      aria-label="Очистить историю диагностики"
                    >
                      <Trash2 size={16} />
                    </button>
                  </div>
                  {playbackDiagnostics.map((event) => {
                    const switched = event.kind === "fallback" && event.toSource;
                    return (
                      <div key={event.id} className="rounded-xl bg-white/[0.05] p-3">
                        <div className="flex items-start justify-between gap-3">
                          <div className="min-w-0">
                            <div
                              className={
                                switched || event.kind === "started"
                                  ? "text-sm font-medium text-emerald-300"
                                  : "text-sm font-medium text-amber-300"
                              }
                            >
                              {event.kind === "started"
                                ? "Воспроизведение началось"
                                : switched
                                  ? "Источник переключён"
                                  : "Воспроизведение остановлено"}
                            </div>
                            <div className="truncate text-sm text-white">
                              {event.artist} — {event.title}
                            </div>
                          </div>
                          <span className="shrink-0 text-[11px] text-slate-500">
                            {relativeTime(event.createdAt)}
                          </span>
                        </div>
                        <p className="mt-1 text-xs leading-relaxed text-slate-400">
                          {switched
                            ? "С " +
                              sourceName(event.fromSource) +
                              " на " +
                              sourceName(event.toSource!) +
                              " · продолжено с " +
                              formatDuration(event.positionSeconds) +
                              ". " +
                              event.message
                            : event.message}
                        </p>
                        {event.fallbackSearchMs !== undefined && (
                          <p className="mt-1 text-xs text-slate-500">
                            Поиск запасного источника: {(event.fallbackSearchMs / 1000).toFixed(1)}{" "}
                            с
                          </p>
                        )}
                        {event.startupMs !== undefined && (
                          <p className="mt-1 text-xs text-slate-500">
                            Время до запуска: {(event.startupMs / 1000).toFixed(1)} с
                          </p>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </Section>,
          )}
          {group(
            "discovery",
            <SettingsDisclosure
              title="Подробная диагностика поиска"
              description="Технический отчёт о работе музыкальных источников"
            >
              <MusicDiscoveryDiagnostics />
            </SettingsDisclosure>,
          )}
        </>
      )}

      {activeCategory.id === "about" &&
        group(
          "about",
          <Section
            title="Помощь и обучение"
            description="Краткая инструкция по основным возможностям Cryon."
          >
            <button
              type="button"
              onClick={() => window.dispatchEvent(new Event("cryon:show-onboarding"))}
              className="flex w-full items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/5 py-3 text-sm text-slate-200 transition-colors hover:border-[var(--app-accent)] hover:text-white"
            >
              <CircleHelp size={17} /> Открыть обучение заново
            </button>
          </Section>,
        )}
    </div>
  );
}
