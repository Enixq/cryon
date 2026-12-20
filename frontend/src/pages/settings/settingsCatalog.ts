import {
  Activity,
  Database,
  Headphones,
  Info,
  LibraryBig,
  Link2,
  ListFilter,
  Music2,
  Palette,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Wrench,
  type LucideIcon,
} from "lucide-react";
export type SettingsCategoryId =
  | "music"
  | "connections"
  | "recommendations"
  | "sound"
  | "appearance"
  | "application"
  | "diagnostics"
  | "about";

export interface SettingsSubcategory {
  id: string;
  title: string;
  description: string;
  icon: LucideIcon;
  keywords: string[];
}

export interface SettingsCategory {
  id: SettingsCategoryId;
  title: string;
  description: string;
  icon: LucideIcon;
  keywords: string[];
  subcategories: SettingsSubcategory[];
}

const category = (
  id: SettingsCategoryId,
  title: string,
  description: string,
  icon: LucideIcon,
  keywords: string[],
  subcategories: SettingsSubcategory[],
): SettingsCategory => ({ id, title, description, icon, keywords, subcategories });

export const SETTINGS_CATEGORIES: SettingsCategory[] = [
  category(
    "music",
    "Музыка",
    "Поиск музыки, свои файлы и перенос избранного.",
    Music2,
    ["источники", "библиотека", "поиск", "коллекция", "приоритет"],
    [
      {
        id: "sources",
        title: "Поиск и источники",
        description: "Приоритет сервисов и правила выбора доступной записи.",
        icon: ListFilter,
        keywords: ["источники", "поиск", "приоритет", "доступность", "правила", "локальная копия"],
      },
      {
        id: "versions",
        title: "Версии треков",
        description: "Ремиксы, оригиналы, контент 18+",
        icon: ListFilter,
        keywords: ["ремикс", "оригинал", "18+", "explicit", "цензура", "версия"],
      },
      {
        id: "library",
        title: "Локальная библиотека",
        description: "Папки с музыкой, сканирование и индекс коллекции.",
        icon: LibraryBig,
        keywords: ["локальная", "папка", "сканирование", "индексация", "библиотека"],
      },
      {
        id: "collection",
        title: "Импорт коллекции",
        description: "Импорт избранного и данных из сторонних сервисов.",
        icon: Database,
        keywords: ["импорт", "избранное", "коллекция", "файл"],
      },
    ],
  ),
  category(
    "connections",
    "Подключения",
    "Вход в аккаунты Яндекса, VK, Spotify и других сервисов.",
    Link2,
    ["oauth", "api", "ключ", "client id", "сервис", "аккаунт"],
    [
      {
        id: "services",
        title: "Музыкальные сервисы",
        description: "Вход и управление подключением",
        icon: Link2,
        keywords: ["сервисы", "аккаунты", "oauth", "api", "ключ", "авторизация"],
      },
      ...(
        [
          ["yandex", "Яндекс Музыка", ["yandex", "яндекс", "токен"]],
          ["spotify", "Spotify", ["spotify", "спотифай", "client id"]],
          ["soundcloud", "SoundCloud", ["soundcloud", "саундклауд"]],
          ["youtube", "YouTube Music", ["youtube", "ютуб", "api key"]],
          ["vk", "VK Музыка", ["vk", "вк", "вконтакте"]],
        ] as const
      ).map(([id, title, aliases]) => ({
        id: "service-" + id,
        title,
        description: "Настройки подключения",
        icon: Link2,
        keywords: [...aliases],
      })),
    ],
  ),
  category(
    "recommendations",
    "Рекомендации",
    "Персонализация, подбор музыки и Intelligence.",
    Sparkles,
    ["рекомендации", "персонализация", "intelligence", "ai", "новая музыка", "авантюрность"],
    [
      {
        id: "recommendations",
        title: "Персонализация",
        description: "Движок рекомендаций, авантюрность и подбор музыки.",
        icon: Sparkles,
        keywords: ["движок", "авантюрность", "подбор", "персонализация", "рекомендации"],
      },
      {
        id: "integrations",
        title: "ListenBrainz, MusicBrainz и AudioMuse",
        description: "Подключение музыкальных интеграций без переменных окружения.",
        icon: Sparkles,
        keywords: ["listenbrainz", "musicbrainz", "audiomuse", "интеграции", "токен"],
      },      {
        id: "lastfm",
        title: "Last.fm",
        description: "Дополнить рекомендации",
        icon: Sparkles,
        keywords: ["last.fm", "lastfm", "ключ"],
      },
      {
        id: "intelligence",
        title: "Intelligence",
        description: "Провайдеры и поведение интеллектуальных функций Cryon.",
        icon: SlidersHorizontal,
        keywords: ["intelligence", "ai", "провайдер", "модель"],
      },
    ],
  ),
  category(
    "sound",
    "Звук",
    "Воспроизведение, качество аудио и эквалайзер.",
    Headphones,
    ["звук", "громкость", "плеер", "эквалайзер", "качество", "плавный переход"],
    [
      {
        id: "playback",
        title: "Воспроизведение",
        description: "Плавный переход, нормализация и качество потока.",
        icon: Headphones,
        keywords: ["плеер", "переход", "нормализация", "качество", "аудио"],
      },
      {
        id: "equalizer",
        title: "Эквалайзер",
        description: "Полосы эквалайзера и готовые пресеты звучания.",
        icon: SlidersHorizontal,
        keywords: ["эквалайзер", "пресет", "полосы", "эффекты"],
      },
    ],
  ),
  category(
    "appearance",
    "Внешний вид",
    "Тема и оформление интерфейса Cryon.",
    Palette,
    ["тема", "цвет", "акцент", "интерфейс", "анимация"],
    [
      {
        id: "appearance",
        title: "Оформление",
        description: "Язык, тема и визуальное представление приложения.",
        icon: Palette,
        keywords: ["тема", "язык", "акцент", "плотность", "анимация"],
      },
    ],
  ),
  category(
    "application",
    "Приложение",
    "Общие функции, обновления, синхронизация и данные.",
    Settings2,
    ["обновления", "профиль", "синхронизация", "хранилище", "сброс", "обучение"],
    [
      {
        id: "general",
        title: "Общие параметры",
        description: "Обновления и базовое поведение приложения.",
        icon: Settings2,
        keywords: ["обновления", "запуск", "поведение"],
      },
      {
        id: "profile",
        title: "Профиль и синхронизация",
        description: "Профиль Cryon, облако и подключённые устройства.",
        icon: Link2,
        keywords: ["профиль", "синхронизация", "облако", "устройства"],
      },
      {
        id: "data",
        title: "Управление данными",
        description: "Сброс локальных данных и настроек.",
        icon: Wrench,
        keywords: ["данные", "хранилище", "сброс", "обслуживание"],
      },
    ],
  ),
  category(
    "diagnostics",
    "Проверка системы",
    "Проверка Cryon API, рекомендаций, интеграций и музыкальных источников.",
    Activity,
    ["проверка системы", "диагностика", "интеграции", "журналы", "ошибки", "состояние", "отчёт"],
    [
      {
        id: "system",
        title: "Проверка системы",
        description: "Проверить Cryon API, рекомендации, AudioMuse и внешние сервисы.",
        icon: Activity,
        keywords: ["проверить всё", "интеграции", "audiomuse", "listenbrainz", "musicbrainz", "last.fm"],
      },
      {
        id: "sources",
        title: "Состояние источников",
        description: "Готовность сервисов и доступность музыкального поиска.",
        icon: Activity,
        keywords: ["источники", "сервисы", "ошибки", "состояние"],
      },
      {
        id: "playback",
        title: "Журналы воспроизведения",
        description: "События запуска, остановки и переключения источников.",
        icon: Activity,
        keywords: ["журналы", "воспроизведение", "переключение", "fallback", "отчёт"],
      },
    ],
  ),
  category(
    "about",
    "О приложении",
    "Справочная информация и помощь по Cryon.",
    Info,
    ["версия", "сборка", "лицензия", "справка", "обучение"],
    [
      {
        id: "about",
        title: "О Cryon",
        description: "Справка о приложении и повторный запуск обучения.",
        icon: Info,
        keywords: ["версия", "сборка", "лицензия", "справка", "обучение"],
      },
    ],
  ),
];

export const LEGACY_SECTION_TO_CATEGORY: Record<string, SettingsCategoryId> = {
  sources: "connections",
  library: "music",
  playback: "sound",
  recommendations: "recommendations",
  diagnostics: "diagnostics",
  app: "application",
};

export function matches(value: string, query: string) {
  return value.toLocaleLowerCase("ru-RU").includes(query.toLocaleLowerCase("ru-RU"));
}
export function findSettingsCategory(id: string | null): SettingsCategory | undefined {
  return SETTINGS_CATEGORIES.find((item) => item.id === id);
}

export function findSettingsPanel(
  category: SettingsCategory,
  id: string | null,
): SettingsSubcategory | undefined {
  return category.subcategories.find((item) => item.id === id);
}
