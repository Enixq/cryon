import { PlaybackStatus } from "../shared/ui/PlaybackStatus";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { Settings, UserRound } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { Sidebar } from "./Sidebar";
import { Topbar } from "./Topbar";
import { NowPlayingPanel } from "./NowPlayingPanel";
import { PlayerBar } from "./PlayerBar";
import { BottomNav } from "./BottomNav";
import { MobileMiniPlayer } from "./MobileMiniPlayer";
import { MobileNowPlayingSheet } from "./MobileNowPlaying";
import { useAudioEngine } from "../store/audioEngine";
import { listeningOutbox } from "../store/listeningOutbox";
import { useRadioAutoplay } from "../shared/lib/useRadioAutoplay";
import { usePlaybackPreload } from "../shared/lib/usePlaybackPreload";
import { usePlaybackView as usePlayerStore } from "../shared/lib/playbackView";
import { useTrackCover } from "../shared/lib/useTrackCover";
import { useCoverPalette } from "../shared/lib/useCoverPalette";
import {
  onYandexConnected,
  onSourceStatusChanged,
  onNotificationsChanged,
  onRecommendationEngineChanged,
} from "../shared/api/client";
import { useNotificationStore } from "../store/notificationStore";
import { usePlaybackSettingsStore } from "../store/playbackSettingsStore";
import { usePlayerPersistence } from "../shared/lib/usePlayerPersistence";
import { useMediaSession } from "../shared/lib/useMediaSession";
import { useAndroidBackButton } from "../shared/lib/useAndroidBackButton";
import { useUiStore } from "../store/uiStore";
import { useMediaQuery, LAYOUT_BREAKPOINTS } from "../shared/lib/useMediaQuery";
import { OnboardingModal } from "./OnboardingModal";
import { EqualizerModal } from "./EqualizerModal";
import { DownloadProgress } from "./DownloadProgress";
import { TrackDiscovery } from "./TrackDiscovery";
import { ShareTrackModal } from "./ShareTrackModal";
import { RouteErrorBoundary } from "./ErrorBoundary";
import { notify } from "../store/notificationStore";
import { apiV1BaseUrl } from "../shared/api/v1";
import { useCloudLifecycle } from "../shared/lib/useCloudLifecycle";
import { startCloudConnect } from "../shared/lib/cloudConnect";
import type { CSSProperties } from "react";

// Ключи запросов, зависящих от подключённых источников: их выдача меняется
// при появлении/смене токена или ключа (например, треки Yandex до токена
// приходят как external_only и не играют прямым потоком, а после токена —
// как stream). Инвалидация заставляет их перезапроситься с активным
// источником без перезапуска приложения.
const SOURCE_DEPENDENT_QUERY_KEYS = [
  ["search"],
  ["recommendations"],
  ["autoMix"],
  ["newReleases"],
  ["collection"],
];

const RECOMMENDATION_QUERY_ROOTS = new Set([
  "recommendations",
  "autoMix",
  "newReleases",
  "collection",
  "recommendationDiagnostic",
  "djCollection",
  "universeRecommendations",
]);

/**
 * Общий каркас приложения: боковая навигация, верхняя строка, контент,
 * правая панель "Сейчас играет" и нижняя панель воспроизведения.
 */
export function AppLayout() {
  useEffect(() => listeningOutbox().attach(), []);
  useCloudLifecycle();
  useEffect(startCloudConnect, []);
  const location = useLocation();
  // Реальный движок воспроизведения (mpv или HTML5 <audio>).
  useAudioEngine();
  // Радио-очередь пополняется заранее, а не в момент её опустошения.
  useRadioAutoplay();
  usePlaybackPreload();
  const queryClient = useQueryClient();

  // Персист состояния плеера (громкость, вкладка, очередь) между запусками.
  usePlayerPersistence();

  // Системные медиа-контролы (SMTC на Windows) + аппаратные медиа-клавиши.
  useMediaSession();

  useEffect(() => {
    let cancelled = false;
    const check = async () => {
      try {
        const base = apiV1BaseUrl();
        if (!base) return;
        const response = await fetch(base + "/v1/system/update");
        if (!response.ok || cancelled) return;
        const release = (await response.json()) as { available?: boolean; latest?: string };
        if (release.available && release.latest) {
          notify({
            kind: "info",
            title: "Доступно обновление Cryon",
            message: `Новая версия ${release.latest} доступна в разделе «Настройки → Приложение».`,
          });
        }
      } catch {
        return;
      }
    };
    void check();
    return () => {
      cancelled = true;
    };
  }, []);

  // Аппаратная кнопка / жест «Назад» на Android: закрыть оверлей → шаг назад по
  // истории → на «Главную» → и только затем выход. Без этого WebView по
  // умолчанию сразу закрывал приложение. Вне нативной оболочки — no-op.
  useAndroidBackButton();

  // Гидратация настроек воспроизведения (нормализация, плавный переход) из
  // хранилища — один раз при старте. audioEngine подписан на этот стор и
  // применяет значения к движку.
  useEffect(() => {
    void usePlaybackSettingsStore.getState().hydrate();
  }, []);

  // Централизованно сбрасываем кэш источникозависимых запросов, когда
  // подключается Yandex или меняется статус любого источника. Слушатель живёт
  // в постоянно смонтированном каркасе (а не на экране настроек, который
  // размонтируется при переходе), поэтому подключение токена сразу делает
  // треки играбельными — без перезапуска (задача 26 в plan.md).
  useEffect(() => {
    const invalidate = () => {
      for (const key of SOURCE_DEPENDENT_QUERY_KEYS) {
        void queryClient.invalidateQueries({ queryKey: key });
      }
    };
    const offYandex = onYandexConnected(invalidate);
    const offStatus = onSourceStatusChanged(invalidate);
    return () => {
      offYandex();
      offStatus();
    };
  }, [queryClient]);

  useEffect(() => {
    const invalidate = () => {
      void queryClient.invalidateQueries({
        predicate: (query) => RECOMMENDATION_QUERY_ROOTS.has(String(query.queryKey[0] ?? "")),
      });
    };
    return onRecommendationEngineChanged(invalidate);
  }, [queryClient]);

  // Оповещения (задача 24): загружаем список из SQLite при старте и
  // перечитываем по событию notifications:changed, которое backend эмитит
  // после записи нового оповещения (сканирование, подключение источника,
  // ошибка воспроизведения). Слушатель в постоянно смонтированном каркасе.
  useEffect(() => {
    const hydrate = useNotificationStore.getState().hydrate;
    void hydrate();
    const off = onNotificationsChanged(() => {
      void hydrate();
    });
    return off;
  }, []);

  const currentTrack = usePlayerStore((s) => s.queue[s.currentIndex]);
  const coverUrl = useTrackCover(currentTrack);
  const accent = useCoverPalette(coverUrl);

  const appAccentStyle = {
    "--app-accent": accent,
  } as CSSProperties;

  // Адаптив каркаса (задача 29). Ниже порогов встроенная панель «Сейчас
  // играет» скрывается и открывается поверх контента как выдвижная, а боковая
  // навигация сворачивается в узкий значковый рельс. Пороги в CSS-пикселях,
  // поэтому корректно срабатывают и на «узком» ноутбуке, и на 1080p с
  // DPI-масштабом 125/150% (WebView2 отдаёт уже масштабированные пиксели).
  const isNarrow = useMediaQuery(LAYOUT_BREAKPOINTS.hideNowPlaying);
  // Телефонная ширина: десктопный каркас целиком заменяется мобильным (нижняя
  // навигация + мини-плеер + полноэкранный «Сейчас играет»). isPhone ⊂ isNarrow
  // (639 < 1179), поэтому авто-закрытие ниже (`!isNarrow && …`) на телефоне не
  // срабатывает — nowPlayingOpen безопасно переиспользуется для мобильного
  // полноэкранного плеера.
  const isPhone = useMediaQuery(LAYOUT_BREAKPOINTS.phone);
  const nowPlayingOpen = useUiStore((s) => s.nowPlayingOpen);
  const setNowPlayingOpen = useUiStore((s) => s.setNowPlayingOpen);
  const nowPlayingCollapsed = useUiStore((s) => s.nowPlayingCollapsed);

  // Когда экран снова расширяется, выдвижная панель больше не нужна: закрываем
  // её, чтобы при возврате на узкий экран она не всплывала сама собой.
  useEffect(() => {
    if (nowPlayingOpen && (!isNarrow || !currentTrack)) setNowPlayingOpen(false);
  }, [currentTrack, isNarrow, nowPlayingOpen, setNowPlayingOpen]);

  // Встроенная панель — только на широком экране И если пользователь не свернул
  // её кнопкой-очередью в плеере. На узком показываем её как выдвижную поверх
  // контента (по кнопке в топбаре / плеере).
  const showInlineNowPlaying = !isNarrow && !nowPlayingCollapsed;
  const showOverlayNowPlaying = isNarrow && nowPlayingOpen && Boolean(currentTrack);

  return (
    <div
      className="relative flex h-screen w-screen overflow-hidden bg-[#07080f] text-slate-200"
      style={appAccentStyle}
    >
      {/* Амбиентный фон, окрашенный текущей палитрой обложки (var(--app-accent)).
          Два мягких радиальных пятна сверху — как в макете Unify Music: цвет
          интерфейса «дышит» вместе с играющим треком. Слой неинтерактивный и
          лежит под всем контентом. */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 z-0 transition-[background] duration-1000"
        style={{
          background:
            "radial-gradient(120% 80% at 15% -10%, color-mix(in srgb, var(--app-accent) 22%, transparent) 0%, transparent 55%), " +
            "radial-gradient(120% 70% at 100% 0%, color-mix(in srgb, var(--app-accent) 14%, transparent) 0%, transparent 50%)",
        }}
      />

      <div className="relative z-10 flex min-h-0 min-w-0 flex-1">
        {isPhone ? (
          /* ── Мобильный каркас (телефон) ─────────────────────────────────
             Скролл-контент на всю высоту, под ним мини-плеер и нижняя
             навигация; полноэкранный «Сейчас играет» — оверлеем поверх. */
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <header
              className="flex shrink-0 items-center justify-end gap-1 border-b border-white/5 px-3 py-2"
              aria-label="Служебные действия"
            >
              <NavLink
                to="/settings"
                aria-label="Настройки"
                className="grid h-9 w-9 place-items-center rounded-lg text-slate-400 hover:bg-white/10 hover:text-white"
              >
                <Settings size={18} />
              </NavLink>
              <NavLink
                to="/profile"
                aria-label="Профиль"
                className="grid h-9 w-9 place-items-center rounded-lg text-slate-400 hover:bg-white/10 hover:text-white"
              >
                <UserRound size={18} />
              </NavLink>
            </header>
            <main className="min-w-0 flex-1 overflow-y-auto overflow-x-hidden px-3 pb-4 pt-[calc(8px+var(--safe-top))] sm:px-4">
              <div
                key={`${location.pathname}${location.search}`}
                className="route-transition h-full"
              >
                <RouteErrorBoundary>
                  <Outlet />
                </RouteErrorBoundary>
              </div>
            </main>
            <PlaybackStatus />
            <MobileMiniPlayer />
            <BottomNav />
          </div>
        ) : (
          /* ── Десктопный каркас: сайдбар + топбар + контент + панели ───── */
          <>
            <Sidebar />

            <div className="flex min-h-0 min-w-0 flex-1 flex-col">
              <Topbar />
              <div className="relative flex min-h-0 flex-1">
                <main className="min-w-0 flex-1 overflow-y-auto px-4 pb-6 sm:px-6">
                  <div
                    key={`${location.pathname}${location.search}`}
                    className="route-transition h-full"
                  >
                    <RouteErrorBoundary>
                      <Outlet />
                    </RouteErrorBoundary>
                  </div>
                </main>

                {showInlineNowPlaying ? <NowPlayingPanel /> : null}

                {/* Выдвижная панель «Сейчас играет» на узких экранах */}
                {showOverlayNowPlaying ? (
                  <>
                    <button
                      type="button"
                      aria-label="Закрыть панель «Сейчас играет»"
                      className="absolute inset-0 z-20 bg-black/50 backdrop-blur-sm"
                      onClick={() => setNowPlayingOpen(false)}
                    />
                    <div className="absolute inset-y-0 right-0 z-30 max-w-[90vw] overflow-hidden shadow-2xl">
                      <NowPlayingPanel onClose={() => setNowPlayingOpen(false)} />
                    </div>
                  </>
                ) : null}
              </div>
              <PlaybackStatus />
              <PlayerBar />
            </div>
          </>
        )}
      </div>

      {/* Полноэкранный мобильный плеер поверх каркаса (z-40 < модалок z-50). */}
      {isPhone && currentTrack ? <MobileNowPlayingSheet open={nowPlayingOpen} /> : null}

      <OnboardingModal />
      <EqualizerModal />
      <ShareTrackModal />
      <TrackDiscovery />
      <DownloadProgress />
    </div>
  );
}
