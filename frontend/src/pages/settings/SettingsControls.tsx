import type { ReactNode } from "react";
import { Check } from "lucide-react";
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
      className="mb-5 flex break-inside-avoid flex-col gap-3 rounded-2xl border border-white/8 bg-white/[0.03] p-5"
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
}: {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <button
      onClick={() => onChange(!checked)}
      className="flex items-center justify-between rounded-xl bg-white/[0.05] p-3 text-left"
    >
      <span className="text-white">{label}</span>
      <span
        className={cn(
          "grid h-6 w-11 items-center rounded-full p-0.5 transition-colors",
          checked ? "bg-[#a855f7]" : "bg-white/15",
        )}
      >
        <span
          className={cn(
            "grid h-5 w-5 place-items-center rounded-full bg-white transition-transform",
            checked ? "translate-x-5" : "translate-x-0",
          )}
        >
          {checked && <Check size={12} className="text-[#a855f7]" />}
        </span>
      </span>
    </button>
  );
}
