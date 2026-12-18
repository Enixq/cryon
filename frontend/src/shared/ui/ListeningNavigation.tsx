import { NavLink, useLocation } from "react-router-dom";
import { Clock3, Library, ListMusic } from "lucide-react";
export function ListeningNavigation() {
  const { pathname } = useLocation();
  const history = pathname === "/history" || pathname === "/stats";
  const playlists = pathname.startsWith("/playlists") || pathname.startsWith("/collections");
  return (
    <nav aria-label="Моя музыка" className="flex flex-wrap gap-2">
      {[
        { to: "/library", label: "Коллекция", icon: Library },
        { to: "/playlists", label: "Плейлисты", icon: ListMusic },
        { to: "/history", label: "История", icon: Clock3 },
      ].map(({ to, label, icon: Icon }) => (
        <NavLink
          key={to}
          to={to}
          className={({ isActive }) =>
            `flex items-center gap-2 rounded-xl border px-3 py-2 text-sm ${isActive ? "border-violet-400/40 bg-violet-500/15 text-violet-200" : "border-white/10 text-slate-400 hover:text-white"}`
          }
        >
          <Icon size={16} />
          {label}
        </NavLink>
      ))}
      <span className="ml-auto flex items-center gap-3 text-xs text-slate-500">
        {history && <NavLink to={pathname === "/stats" ? "/history" : "/stats"} className="hover:text-white">{pathname === "/stats" ? "Хронология" : "Статистика"}</NavLink>}
        {playlists && <NavLink to="/collections" className="hover:text-white">Умные коллекции</NavLink>}
      </span>
    </nav>
  );
}
