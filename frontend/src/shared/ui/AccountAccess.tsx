import { useEffect, useState } from "react";
import * as App from "../../../wailsjs/go/main/App";
import { switchBrowserProfile } from "../lib/profileSession";
import { stopLocalPlayback } from "../lib/localPlayback";
import { configureNativeAndroidConnect } from "../lib/nativeAndroidPlayer";
import { isWailsRuntime } from "../api/client";

export function SavedProfiles() {
  const [profiles, setProfiles] = useState<
    { id: string; name: string; guest: boolean; active: boolean; hasSession: boolean }[]
  >([]);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!isWailsRuntime()) return;
    let active = true;
    void App.CloudSavedProfiles()
      .then((p) => {
        if (active) setProfiles(p);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  async function select(id: string, forget = false) {
    try {
      const previous = await App.CloudActiveProfile();
      if (
        forget &&
        !window.confirm(
          "Удалить этот профиль и его локальные данные с устройства? Данные Cloud останутся на сервере.",
        )
      )
        return;
      configureNativeAndroidConnect({ enabled: false });
      await stopLocalPlayback();
      if (forget) {
        await App.CloudForgetProfile(id);
      } else await App.CloudSwitchProfile(id);
      const next = await App.CloudActiveProfile();
      switchBrowserProfile(previous.id, next.id);
      if (forget) localStorage.removeItem("cryon.profile." + id);
      window.location.reload();
    } catch {
      setError("Не удалось переключить профиль. Если сессия завершена, войдите заново.");
    }
  }
  if (profiles.length < 2) return null;
  return (
    <div className="mt-5 space-y-2 text-sm">
      <p className="text-slate-400">Профили на устройстве</p>
      {profiles.map((p) => (
        <div
          key={p.id}
          className="flex items-center justify-between gap-2 rounded-xl bg-white/5 p-2"
        >
          <button
            disabled={p.active || !p.hasSession}
            className="text-fuchsia-300 disabled:text-slate-500"
            onClick={() => void select(p.id)}
          >
            {p.name}
            {p.active ? " · текущий" : !p.hasSession ? " · нужен вход" : ""}
          </button>
          {!p.guest && (
            <button className="text-xs text-slate-400" onClick={() => void select(p.id, true)}>
              Удалить с устройства
            </button>
          )}
        </div>
      ))}
      {error && (
        <p role="alert" className="text-rose-300">
          {error}
        </p>
      )}
    </div>
  );
}

export function AccountRecovery() {
  const [open, setOpen] = useState(false),
    [email, setEmail] = useState(""),
    [token, setToken] = useState(""),
    [password, setPassword] = useState(""),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false);
  const input = "w-full rounded-xl border border-white/10 bg-black/20 px-4 py-3 text-sm";
  async function run(confirm: boolean) {
    setBusy(true);
    setMessage("");
    try {
      if (confirm) {
        await App.CloudConfirmRecovery(token, password);
        setPassword("");
        setToken("");
        setMessage("Пароль изменён. Войдите с новым паролем.");
      } else {
        const delivery = await App.CloudRequestRecovery(email);
        setMessage(
          delivery
            ? "Если этот email зарегистрирован, на него придёт одноразовый код."
            : "Почтовая служба пока не настроена на сервере. Восстановление временно недоступно.",
        );
      }
    } catch {
      setMessage("Не удалось выполнить запрос. Проверьте код и подключение.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="mt-3 text-sm">
      <button type="button" className="text-fuchsia-300" onClick={() => setOpen(!open)}>
        Забыли пароль?
      </button>
      {open && (
        <div className="mt-3 space-y-3">
          <input
            className={input}
            type="email"
            aria-label="Email восстановления"
            placeholder="Email аккаунта"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
          <button
            type="button"
            disabled={busy || !email.includes("@")}
            onClick={() => void run(false)}
          >
            Отправить код восстановления
          </button>
          <input
            className={input}
            aria-label="Код восстановления"
            placeholder="Одноразовый код из письма"
            value={token}
            onChange={(e) => setToken(e.target.value.trim())}
          />
          <input
            className={input}
            type="password"
            autoComplete="new-password"
            aria-label="Новый пароль восстановления"
            placeholder="Новый пароль (от 8 символов)"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <button
            type="button"
            disabled={busy || token.length !== 64 || password.length < 8}
            onClick={() => void run(true)}
          >
            Сохранить новый пароль
          </button>
          {message && (
            <p role="status" className="text-slate-400">
              {message}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

export function AccountSecurity() {
  const [email, setEmail] = useState(""),
    [verified, setVerified] = useState(false),
    [token, setToken] = useState(""),
    [current, setCurrent] = useState(""),
    [next, setNext] = useState(""),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    void App.CloudAccount()
      .then((a) => {
        if (active) {
          setEmail(a.email);
          setVerified(a.emailVerified);
        }
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  async function run(action: () => Promise<unknown>, success: string) {
    setBusy(true);
    setMessage("");
    try {
      await action();
      setMessage(success);
    } catch {
      setMessage(
        "Не удалось выполнить действие. Проверьте пароль или код; отправка писем требует настроенной почтовой службы.",
      );
    } finally {
      setBusy(false);
    }
  }
  const input = "rounded-xl border border-white/10 bg-black/20 px-3 py-2 text-sm";
  return (
    <div className="mt-5 space-y-3 border-t border-white/10 pt-4 text-sm">
      <p>
        {email || "Email аккаунта"} · {verified ? "Подтверждён" : "Не подтверждён"}
      </p>
      {!verified && (
        <div className="flex flex-wrap gap-2">
          <button
            disabled={busy}
            onClick={() =>
              void run(() => App.CloudRequestVerification(), "Код отправлен на email аккаунта")
            }
          >
            Подтвердить email
          </button>
          <input
            className={input}
            aria-label="Код подтверждения email"
            placeholder="Код из письма"
            value={token}
            onChange={(e) => setToken(e.target.value.trim())}
          />
          <button
            disabled={busy || token.length !== 64}
            onClick={() =>
              void run(async () => {
                await App.CloudConfirmVerification(token);
                setVerified(true);
                setToken("");
              }, "Email подтверждён")
            }
          >
            Применить код
          </button>
        </div>
      )}
      <p className="text-slate-400">Смена пароля завершит все сеансы аккаунта.</p>
      <div className="flex flex-wrap gap-2">
        <input
          className={input}
          type="password"
          autoComplete="current-password"
          aria-label="Текущий пароль"
          placeholder="Текущий пароль"
          value={current}
          onChange={(e) => setCurrent(e.target.value)}
        />
        <input
          className={input}
          type="password"
          autoComplete="new-password"
          aria-label="Новый пароль"
          placeholder="Новый пароль"
          value={next}
          onChange={(e) => setNext(e.target.value)}
        />
        <button
          disabled={busy || !current || next.length < 8}
          onClick={() =>
            void run(async () => {
              await App.CloudChangePassword(current, next);
              setCurrent("");
              setNext("");
              await App.LogoutAccount();
              window.location.reload();
            }, "Пароль изменён")
          }
        >
          Изменить пароль
        </button>
      </div>
      {message && (
        <p role="status" className="text-slate-400">
          {message}
        </p>
      )}
    </div>
  );
}
