import { Sparkles } from "lucide-react";
import { useEffect, useState } from "react";
import { NavLink } from "react-router-dom";
import { getSetting, onRecommendationEngineChanged } from "../api/client";

type Engine = "v1" | "v2";

export function RecommendationEngineBadge() {
  const [engine, setEngine] = useState<Engine>("v1");

  useEffect(() => {
    let active = true;
    const load = async () => {
      const value = await getSetting("reco.engine");
      if (active) setEngine(value === "v2" ? "v2" : "v1");
    };

    void load();
    const offBackend = onRecommendationEngineChanged(() => void load());
    const onBrowserChange = () => void load();
    window.addEventListener("cryon:recommendation-engine-changed", onBrowserChange);

    return () => {
      active = false;
      offBackend();
      window.removeEventListener("cryon:recommendation-engine-changed", onBrowserChange);
    };
  }, []);

  return (
    <NavLink
      to="/settings"
      className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-white/10 bg-white/[.04] px-2.5 text-xs text-slate-300 transition hover:border-white/20 hover:bg-white/[.08] hover:text-white"
      title="Активный рекомендательный движок для подборок, радио и DJ"
      aria-label={"Активный рекомендательный движок " + engine}
    >
      <Sparkles size={14} className={engine === "v2" ? "text-violet-300" : "text-slate-400"} />
      <span>{engine === "v2" ? "Рекомендации v2" : "Рекомендации v1"}</span>
      <span className={engine === "v2" ? "text-emerald-300" : "text-slate-500"}>активен</span>
    </NavLink>
  );
}
