import type { ReactNode } from "react";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "../../shared/lib/cn";

export function Section({
  title,
  description,
  children,
  anchorRef,
}: {
  title: string;
  description: string;
  children: ReactNode;
  anchorRef?: React.RefObject<HTMLDivElement | null>;
}) {
  return (
    <section
      ref={anchorRef}
      className="flex flex-col gap-4 rounded-2xl border border-white/[0.08] bg-white/[0.025] p-4 sm:p-5"
    >
      <div>
        <h2 className="text-lg font-semibold text-white">{title}</h2>
        <p className="text-sm text-slate-400">{description}</p>
      </div>
      {children}
    </section>
  );
}

export function Toggle({
  label,
  checked,
  onChange,
  description,
  disabled,
}: {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  description?: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className="flex w-full items-center justify-between gap-4 rounded-xl px-1 py-3 text-left hover:bg-white/[0.035] disabled:opacity-50"
    >
      <span className="min-w-0">
        <span className="block text-sm font-medium text-white">{label}</span>
        {description && <span className="mt-1 block text-xs text-slate-400">{description}</span>}
      </span>
      <span
        className={cn(
          "grid h-6 w-11 shrink-0 items-center rounded-full p-0.5 transition-colors",
          checked ? "bg-[var(--app-accent)]" : "bg-white/15",
        )}
      >
        <span
          className={cn(
            "grid h-5 w-5 place-items-center rounded-full bg-white transition-transform",
            checked ? "translate-x-5" : "translate-x-0",
          )}
        >
          {checked && <Check size={12} className="text-[var(--app-accent)]" />}
        </span>
      </span>
    </button>
  );
}

export function SettingsDisclosure({
  title,
  description,
  children,
  defaultOpen = false,
}: {
  title: string;
  description?: string;
  children: ReactNode;
  defaultOpen?: boolean;
}) {
  return (
    <details
      open={defaultOpen || undefined}
      className="group/disclosure rounded-xl border border-white/[0.07] bg-white/[0.025]"
    >
      <summary className="flex cursor-pointer list-none items-center justify-between gap-3 rounded-xl p-4 hover:bg-white/[0.03] [&::-webkit-details-marker]:hidden">
        <span>
          <span className="block text-sm font-medium text-white">{title}</span>
          {description && <span className="mt-1 block text-xs text-slate-400">{description}</span>}
        </span>
        <ChevronDown
          size={18}
          className="shrink-0 text-slate-400 transition-transform group-open/disclosure:rotate-180"
        />
      </summary>
      <div className="px-4 pb-4 pt-1">{children}</div>
    </details>
  );
}
