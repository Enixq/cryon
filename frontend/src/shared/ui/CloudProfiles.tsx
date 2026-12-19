import { useEffect, useState } from "react";
import { Cloud, RefreshCw, Smartphone, Download, LogIn } from "lucide-react";
import { currentAccount, isWailsRuntime, logoutAccount } from "../api/client";
import { requestAccountLogin } from "../lib/profileSession";
import * as App from "../../../wailsjs/go/main/App";
import { AccountSecurity, SavedProfiles } from "./AccountAccess";
type Profile = { id: string; name: string; guest: boolean };
type Device = {
  id: string;
  name: string;
  status: string;
  platform?: string;
  appVersion?: string;
  createdAt?: string;
  lastSeenAt?: string;
  current?: boolean;
};
type SyncStatus = { state: string; pending: number; lastSuccess: string; message: string };

export function CloudProfiles() {
  const [profile, setProfile] = useState<Profile>();
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [devices, setDevices] = useState<Device[]>([]);
  const [showDevices, setShowDevices] = useState(false);
  const [sync, setSync] = useState<SyncStatus>();
  const [historySharing, setHistorySharing] = useState(false);
  useEffect(() => {
    if (!isWailsRuntime()) return;
    void App.CloudHistorySharing()
      .then(setHistorySharing)
      .catch(() => {});
  }, []);
  useEffect(() => {
    if (!profile || profile.guest) return;
    let active = true;
    const update = () =>
      void App.CloudStatus()
        .then((value) => {
          if (active) setSync(value);
        })
        .catch(() => {});
    update();
    const timer = setInterval(update, 2000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [profile]);
  useEffect(() => {
    let active = true;
    if (isWailsRuntime()) {
      void App.CloudActiveProfile()
        .then((p) => {
          if (active) setProfile(p);
        })
        .catch(() => {});
    }
    void currentAccount()
      .then((a) => {
        if (!active) return;
        setEmail(a?.email || "");
        if (!isWailsRuntime() && a) {
          setProfile({ id: a.id, name: a.login, guest: a.isGuest });
        }
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  async function run(action: () => Promise<unknown>, success = "Готово") {
    setBusy(true);
    setMessage("");
    try {
      await action();
      setMessage(success);
    } catch {
      setMessage("Не удалось связаться с Cryon Cloud. Проверьте подключение и повторите попытку.");
    } finally {
      setBusy(false);
    }
  }
  if (!profile) return null;
  const button =
    "inline-flex items-center gap-2 rounded-xl border border-white/10 px-4 py-2.5 text-sm text-white/80 transition hover:bg-white/5 disabled:opacity-50";
  return (
    <section id="account" className="rounded-2xl border border-white/10 bg-white/[.02] p-5 sm:p-6">
      <div className="flex items-start gap-4">
        <div className="grid size-12 shrink-0 place-items-center rounded-2xl bg-fuchsia-500/15 text-fuchsia-300">
          <Cloud size={24} />
        </div>
        <div>
          <h2 className="text-lg font-semibold text-white">
            {profile.guest ? "Гостевой профиль" : profile.name}
          </h2>
          <p className="mt-1 text-sm text-slate-400">
            {profile.guest
              ? "Музыка и настройки сохраняются на этом устройстве."
              : email || "Аккаунт Cryon"}
          </p>
          <p className="mt-2 text-sm text-slate-400">
            {profile.guest
              ? "Войдите в аккаунт для синхронизации избранного."
              : "Избранное синхронизируется между вашими устройствами."}
          </p>
        </div>
      </div>
      <div className="mt-5 flex flex-wrap gap-3">
        {profile.guest ? (
          <button className={button} onClick={requestAccountLogin}>
            <LogIn size={16} />
            Войти в аккаунт
          </button>
        ) : (
          <>
            <button
              className={button}
              disabled={busy}
              onClick={() => void run(() => App.CloudSyncOnce(), "Избранное синхронизировано")}
            >
              <RefreshCw size={16} className={busy ? "animate-spin" : ""} />
              Синхронизировать
            </button>
            <button
              className={button}
              disabled={busy}
              onClick={() =>
                void run(
                  () => App.CloudImportGuestFavorites(),
                  "Гостевое избранное добавлено в очередь синхронизации",
                )
              }
            >
              <Download size={16} />
              Импортировать гостевое избранное
            </button>
            <button
              className={button}
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  if (!showDevices) setDevices((await App.CloudDevices()) as Device[]);
                  setShowDevices(!showDevices);
                }, "")
              }
            >
              <Smartphone size={16} />
              {showDevices ? "Скрыть активные сессии" : "Активные сессии"}
            </button>
            <button
              className={button}
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await logoutAccount();
                  window.location.reload();
                })
              }
            >
              Выйти из аккаунта
            </button>
          </>
        )}
      </div>
      {!profile.guest && (
        <p className="mt-3 text-xs text-slate-500">
          Гостевая библиотека остаётся отдельно. Вы можете импортировать её по своему желанию.
        </p>
      )}
      {!profile.guest && sync && (
        <div className="mt-4 space-y-1 text-sm text-slate-400" aria-live="polite">
          <p>
            {sync.state === "syncing"
              ? "Синхронизируется…"
              : sync.state === "synced"
                ? "Синхронизация завершена"
                : sync.state === "offline"
                  ? "Нет соединения"
                  : sync.state === "auth_required"
                    ? "Требуется повторный вход"
                    : "Ожидание синхронизации"}
          </p>
          <p>Ожидают отправки: {sync.pending}</p>
          {sync.lastSuccess && (
            <p>Последняя синхронизация: {new Date(sync.lastSuccess).toLocaleString()}</p>
          )}
          {sync.message && <p>{sync.message}</p>}
        </div>
      )}
      {showDevices && (
        <div className="mt-4 space-y-2">
          {devices.filter((d) => d.status === "active").length === 0 && (
            <p className="text-sm text-slate-400">Нет подключённых устройств</p>
          )}
          {devices
            .filter((d) => d.status === "active")
            .map((d) => (
              <div
                key={d.id}
                className="flex items-center justify-between gap-3 rounded-xl bg-white/5 p-3 text-sm"
              >
                <span>
                  {d.name || "Устройство"}
                  {d.current ? " · это устройство" : ""}
                  <small className="block text-slate-500">
                    {d.platform} {d.appVersion}
                    {d.createdAt
                      ? " · подключено " + new Date(d.createdAt).toLocaleDateString()
                      : ""}
                    {d.lastSeenAt ? " · активность " + new Date(d.lastSeenAt).toLocaleString() : ""}
                  </small>
                  <span className="ml-2 text-slate-500">
                    {d.status === "active" ? "Подключено" : "Доступ отозван"}
                  </span>
                </span>
                <button
                  className="text-fuchsia-300 disabled:text-slate-600"
                  disabled={busy || d.status !== "active"}
                  onClick={() =>
                    void run(async () => {
                      await App.CloudRevokeDevice(d.id);
                      setDevices((await App.CloudDevices()) as Device[]);
                    }, "Доступ устройства отозван")
                  }
                >
                  Отключить
                </button>
                <button
                  className="text-fuchsia-300"
                  disabled={busy}
                  onClick={() => {
                    const name = window.prompt("Имя устройства", d.name);
                    if (name?.trim())
                      void run(async () => {
                        await App.CloudRenameDevice(d.id, name.trim());
                        setDevices((await App.CloudDevices()) as Device[]);
                      }, "Имя сохранено");
                  }}
                >
                  Переименовать
                </button>
              </div>
            ))}
        </div>
      )}
      <SavedProfiles />
      {!profile.guest && (
        <label className="mt-5 flex items-start gap-3 text-sm text-slate-300">
          <input
            type="checkbox"
            checked={historySharing}
            disabled={busy}
            onChange={(e) => {
              const enabled = e.target.checked;
              void run(
                async () => {
                  await App.CloudSetHistorySharing(enabled);
                  setHistorySharing(enabled);
                },
                enabled
                  ? "История новых прослушиваний синхронизируется"
                  : "История остаётся на устройстве",
              );
            }}
          />
          <span>
            Синхронизировать историю прослушиваний с этого устройства
            <small className="block text-slate-500">
              По умолчанию выключено. Прежняя локальная история не отправляется. Выключение не
              удаляет ранее отправленные события из Cloud.
            </small>
          </span>
        </label>
      )}
      {!profile.guest && <AccountSecurity />}
      <p role="status" aria-live="polite" className="mt-3 text-sm text-slate-400">
        {busy ? "Подождите…" : message}
      </p>
    </section>
  );
}
