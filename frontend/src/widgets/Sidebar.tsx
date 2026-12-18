import { ConnectDevices } from "../shared/ui/ConnectDevices";
import {
  Home,
  Library,
  Search,
  Settings,
  ChevronDown,
  LogIn,
  LogOut,
  UserRound,
} from "lucide-react";
import { NavLink, useLocation, useNavigate } from "react-router-dom";
import { useEffect, useState } from "react";
import { requestAccountLogin } from "../shared/lib/profileSession";
import { cn } from "../shared/lib/cn";
import {
  currentAccount,
  logoutAccount,
  type LocalAccount,
} from "../shared/api/client";
import { LogoFull, LogoMark } from "../shared/ui/Logo";
import { useUiStore } from "../store/uiStore";
import { useMediaQuery, LAYOUT_BREAKPOINTS } from "../shared/lib/useMediaQuery";

const navItems = [
  { to: "/", label: "Главная", icon: Home, end: true },
  { to: "/search", label: "Поиск", icon: Search },
  { to: "/library", label: "Моя музыка", icon: Library },
];
const musicViews = [
  { to: "/library", label: "Коллекция" },
  { to: "/playlists", label: "Плейлисты" },
  { to: "/history", label: "История" },
];

export function Sidebar() {
  const navigate = useNavigate();
  const location = useLocation();
  const [account, setAccount] = useState<LocalAccount | null>(null);
  const [profileOpen, setProfileOpen] = useState(false);
  const [accountError, setAccountError] = useState("");
  useEffect(() => {
    void currentAccount()
      .then(setAccount)
      .catch(() => {});
  }, []);
  useEffect(() => {
    if (!profileOpen) return;
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") setProfileOpen(false);
    };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [profileOpen]);
  const accountName = account && !account.isGuest ? account.login : "Гость";
  const accountLabel = account && !account.isGuest ? "Cryon Cloud" : "Локальный профиль";
  const openAccount = () => {
    setProfileOpen(false);
    navigate("/profile");
  };
  async function signOut() {
    try {
      await logoutAccount();
      window.location.reload();
    } catch {
      setAccountError("Не удалось выйти. Попробуйте ещё раз.");
    }
  }

  // Адаптив (задача 29): на узком экране панель принудительно сворачивается
  // в значковый рельс; на широком уважаем ручной флаг из топбара.
  const forceCollapse = useMediaQuery(LAYOUT_BREAKPOINTS.collapseSidebar);
  const manualCollapsed = useUiStore((s) => s.sidebarCollapsed);
  const collapsed = forceCollapse || manualCollapsed;

  return (
    <aside
      className={cn(
        "app-sidebar flex min-h-0 shrink-0 flex-col gap-4 overflow-hidden border-r border-white/5 bg-[#0c0e1a]/60 py-4 transition-[width] duration-200",
        collapsed ? "w-[68px] items-center px-2" : "w-[248px] px-4",
      )}
    >
      {/* Логотип */}
      {collapsed ? (
        <LogoMark size={36} className="mx-auto" />
      ) : (
        <LogoFull className="px-2" size={36} />
      )}

      <div className="sidebar-scroll flex min-h-0 w-full flex-1 flex-col gap-5 overflow-y-auto overscroll-contain">
        {/* Три главных раздела. Остальные представления открываются внутри «Моей музыки». */}
        <nav className={cn("flex flex-col gap-1", collapsed && "w-full items-center")}>
          {navItems.map(({ to, label, icon: Icon, end }) => (
            <NavLink
              key={to}
              to={to}
              end={end}
              title={collapsed ? label : undefined}
              className={({ isActive }) =>
                cn(
                  "flex items-center rounded-xl text-[15px] font-medium transition-colors",
                  collapsed ? "h-11 w-11 justify-center" : "gap-3 px-3 py-2.5",
                  isActive ? "text-white" : "text-slate-400 hover:bg-white/5 hover:text-white",
                )
              }
              style={({ isActive }) =>
                isActive ? { backgroundColor: "var(--app-accent)" } : undefined
              }
            >
              <Icon size={20} />
              {!collapsed && <span>{label}</span>}
            </NavLink>
          ))}
        </nav>
      </div>

      {/* Нижняя часть: настройки + профиль. Раньше здесь были ещё иконки
          «Оформление» (рубашка) и «Тема» (луна), но обе вели в те же настройки,
          а обещанных ими экранов нет — иконки вводили в заблуждение, поэтому
          убраны. Осталась одна честная кнопка: шестерёнка → настройки. */}
      <div
        className={cn(
          "flex shrink-0 flex-col gap-3 border-t border-white/5 pt-3",
          collapsed && "w-full items-center",
        )}
      >
        <div
          className={cn("flex items-center gap-4 text-slate-400", collapsed ? "flex-col" : "px-3")}
        >
          <NavLink
            to="/settings"
            className="transition-colors hover:text-white"
            aria-label="Настройки"
            title="Настройки"
          >
            <Settings size={18} />
          </NavLink>
          <ConnectDevices />
        </div>

        {profileOpen && (
          <div
            role="menu"
            aria-label="Аккаунт"
            className="rounded-xl border border-white/10 bg-[#141520] p-2 text-sm shadow-xl"
          >
            <button
              role="menuitem"
              onClick={openAccount}
              className="flex w-full items-center gap-2 rounded-lg p-2 text-left hover:bg-white/5"
            >
              <UserRound size={16} />
              Мой профиль
            </button>
            {account && !account.isGuest ? (
              <button
                role="menuitem"
                onClick={() => void signOut()}
                className="flex w-full items-center gap-2 rounded-lg p-2 text-left hover:bg-white/5"
              >
                <LogOut size={16} />
                Выйти из аккаунта
              </button>
            ) : (
              <button
                role="menuitem"
                onClick={requestAccountLogin}
                className="flex w-full items-center gap-2 rounded-lg p-2 text-left hover:bg-white/5"
              >
                <LogIn size={16} />
                Войти в аккаунт
              </button>
            )}
            {accountError && (
              <p role="alert" className="p-2 text-rose-300">
                {accountError}
              </p>
            )}
          </div>
        )}
        {collapsed ? (
          <button
            type="button"
            onClick={() => setProfileOpen(!profileOpen)}
            className="grid h-10 w-10 place-items-center rounded-xl bg-white/5 transition-colors hover:bg-white/10"
            title={`${accountName} — ${accountLabel}`}
            aria-expanded={profileOpen}
            aria-haspopup="menu"
            aria-label={`Профиль: ${accountName}, ${accountLabel}`}
          >
            <div
              className="h-8 w-8 rounded-lg"
              style={{ background: "linear-gradient(135deg, #ec4899, #8b5cf6)" }}
            />
          </button>
        ) : (
          <button
            type="button"
            onClick={() => setProfileOpen(!profileOpen)}
            aria-expanded={profileOpen}
            aria-haspopup="menu"
            aria-label={`Профиль: ${accountName}, ${accountLabel}`}
            className="flex items-center gap-3 rounded-xl bg-white/5 px-3 py-2.5 text-left transition-colors hover:bg-white/10"
          >
            <div
              className="h-9 w-9 rounded-lg"
              style={{ background: "linear-gradient(135deg, #ec4899, #8b5cf6)" }}
            />
            <div className="flex-1">
              <div className="text-sm font-semibold text-white">{accountName}</div>
              <div className="text-xs text-[#c084fc]">{accountLabel}</div>
            </div>
            <ChevronDown size={16} className="text-slate-400" />
          </button>
        )}
      </div>
    </aside>
  );
}
