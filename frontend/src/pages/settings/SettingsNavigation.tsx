import { ArrowLeft, ArrowRight, Search, Settings2, type LucideIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { PageHeader } from "../../shared/ui/PageHeader";
import { cn } from "../../shared/lib/cn";
import {
  SETTINGS_CATEGORIES,
  matches,
  type SettingsCategory,
  type SettingsCategoryId,
  type SettingsSubcategory,
} from "./settingsCatalog";
function CardButton({
  icon: Icon,
  title,
  description,
  onClick,
  compact = false,
}: {
  icon: LucideIcon;
  title: string;
  description: string;
  onClick: () => void;
  compact?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "group flex w-full items-start gap-4 rounded-2xl border border-white/[0.08] bg-white/[0.035] text-left transition-colors hover:border-[color-mix(in_srgb,var(--app-accent)_45%,transparent)] hover:bg-white/[0.065]",
        compact ? "min-h-[92px] p-4" : "min-h-[116px] p-4 sm:p-5",
      )}
    >
      <span className="grid h-11 w-11 shrink-0 place-items-center rounded-xl bg-[color-mix(in_srgb,var(--app-accent)_16%,transparent)] text-[var(--app-accent)]">
        <Icon size={21} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex items-center justify-between gap-3">
          <span className={cn("font-semibold text-white", compact ? "text-base" : "text-lg")}>
            {title}
          </span>
          <ArrowRight
            size={18}
            className="shrink-0 text-slate-500 transition-transform group-hover:translate-x-1 group-hover:text-[var(--app-accent)]"
          />
        </span>
        <span className="mt-2 text-sm leading-relaxed text-slate-400">{description}</span>
      </span>
    </button>
  );
}

export function SettingsCatalog({
  onSelectCategory,
  onSelectPanel,
}: {
  onSelectCategory: (category: SettingsCategoryId) => void;
  onSelectPanel: (category: SettingsCategoryId, panel: string) => void;
}) {
  const [query, setQuery] = useState("");
  const normalizedQuery = query.trim();
  const results = useMemo(() => {
    if (!normalizedQuery) return [];
    return SETTINGS_CATEGORIES.flatMap<{
      category: SettingsCategory;
      panel?: SettingsSubcategory;
      type: "category" | "panel";
    }>((item) => {
      const categoryText = [item.title, item.description, ...item.keywords].join(" ");
      const categoryMatches = matches(categoryText, normalizedQuery);
      const categoryResult = categoryMatches
        ? [{ type: "category" as const, category: item, panel: undefined }]
        : [];
      const panelResults = item.subcategories
        .filter((panel) =>
          matches([panel.title, panel.description, ...panel.keywords].join(" "), normalizedQuery),
        )
        .map((panel) => ({ type: "panel" as const, category: item, panel }));
      return panelResults.length ? panelResults : categoryResult;
    });
  }, [normalizedQuery]);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="Настройки"
        subtitle="Управляйте музыкой, подключениями и поведением Cryon."
        icon={Settings2}
      />
      <label className="relative block">
        <Search
          size={18}
          className="pointer-events-none absolute left-4 top-1/2 -translate-y-1/2 text-slate-500"
        />
        <span className="sr-only">Поиск по настройкам</span>
        <input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="Найти настройку, сервис или параметр"
          className="h-12 w-full rounded-2xl border border-white/10 bg-white/[0.04] pl-11 pr-4 text-sm text-white outline-none transition-colors placeholder:text-slate-500 focus:border-[color-mix(in_srgb,var(--app-accent)_60%,transparent)]"
        />
      </label>
      {normalizedQuery && (
        <div className="rounded-2xl border border-white/[0.08] bg-white/[0.025] p-3">
          <div className="px-2 pb-2 text-xs font-semibold uppercase tracking-[0.16em] text-slate-500">
            Результаты поиска
          </div>
          {results.length === 0 ? (
            <p className="px-2 py-4 text-sm text-slate-400">
              Ничего не найдено. Попробуйте другое слово.
            </p>
          ) : (
            <div className="flex flex-col gap-1">
              {results.map((result) => (
                <button
                  key={`${result.category.id}:${result.panel?.id ?? "category"}`}
                  type="button"
                  onClick={() =>
                    result.panel
                      ? onSelectPanel(result.category.id, result.panel.id)
                      : onSelectCategory(result.category.id)
                  }
                  className="flex items-center gap-3 rounded-xl px-3 py-3 text-left transition-colors hover:bg-white/[0.06]"
                >
                  <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-white/[0.06] text-[var(--app-accent)]">
                    {result.panel ? (
                      <result.panel.icon size={17} />
                    ) : (
                      <result.category.icon size={17} />
                    )}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm font-medium text-white">
                      {result.panel?.title ?? result.category.title}
                    </span>
                    <span className="block truncate text-xs text-slate-500">
                      {result.panel ? result.category.title : result.category.description}
                    </span>
                  </span>
                  <ArrowRight size={16} className="text-slate-500" />
                </button>
              ))}
            </div>
          )}
        </div>
      )}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        {SETTINGS_CATEGORIES.map((item) => (
          <CardButton
            key={item.id}
            icon={item.icon}
            title={item.title}
            description={item.description}
            onClick={() => onSelectCategory(item.id)}
          />
        ))}
      </div>
    </div>
  );
}

export function SettingsPanelHeader({
  category,
  title,
  description,
  onBack,
  onSelectCategory,
}: {
  category: SettingsCategory;
  title: string;
  description: string;
  onBack: () => void;
  onSelectCategory: (category: SettingsCategoryId) => void;
}) {
  return (
    <div className="space-y-4">
      <PageHeader
        title={title}
        subtitle={description}
        icon={category.icon}
        actions={
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-2 rounded-xl bg-white/[0.06] px-3 py-2 text-sm text-slate-300 transition-colors hover:bg-white/10 hover:text-white"
          >
            <ArrowLeft size={16} /> Все настройки
          </button>
        }
      />
      <div className="flex items-center gap-3 border-b border-white/[0.08] pb-3">
        <label htmlFor="settings-category" className="text-xs text-slate-400">
          Раздел
        </label>
        <select
          id="settings-category"
          value={category.id}
          onChange={(event) => onSelectCategory(event.target.value as SettingsCategoryId)}
          className="min-w-0 rounded-lg border border-white/[0.08] bg-[#181b23] px-3 py-2 text-sm text-white outline-none focus:border-[var(--app-accent)]"
        >
          {SETTINGS_CATEGORIES.map((item) => (
            <option key={item.id} value={item.id}>
              {item.title}
            </option>
          ))}
        </select>
      </div>
    </div>
  );
}
