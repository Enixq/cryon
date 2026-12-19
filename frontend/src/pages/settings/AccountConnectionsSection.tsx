import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { SettingsDisclosure } from "./SettingsControls";
import {
  startSpotifyLogin,
  listAccountConnections,
  setOAuthApplicationConfig,
} from "../../shared/api/client";

export function AccountConnectionsSection({
  service,
}: {
  service: "spotify" | "youtube" | "soundcloud";
}) {
  const queryClient = useQueryClient();
  const {
    data: connections = [],
    isLoading,
    isError,
  } = useQuery({
    queryKey: ["accountConnections"],
    queryFn: listAccountConnections,
  });
  const connection = connections.find((item) => item.service === service);
  const [clientID, setClientID] = useState("");
  const [clientSecret, setClientSecret] = useState("");
  const needsSecret = service === "soundcloud";
  const mutation = useMutation({
    mutationFn: () => setOAuthApplicationConfig(service, clientID.trim(), clientSecret.trim()),
    onSuccess: () => {
      setClientID("");
      setClientSecret("");
      queryClient.invalidateQueries({ queryKey: ["accountConnections"] });
    },
  });
  const login = useMutation({
    mutationFn: startSpotifyLogin,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["accountConnections"] }),
  });
  if (isLoading) return <p className="py-2 text-sm text-slate-400">Проверяем аккаунт…</p>;
  if (isError || !connection)
    return <p className="py-2 text-sm text-slate-400">Не удалось получить сведения об аккаунте.</p>;

  return (
    <div className="space-y-3 rounded-xl bg-white/[0.035] p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 className="text-sm font-medium text-white">Личный аккаунт</h3>
          <p
            className={
              "mt-1 text-xs " +
              (connection.accountConnected ? "text-emerald-400" : "text-slate-400")
            }
          >
            {connection.accountConnected
              ? "Аккаунт подключён"
              : service === "spotify"
                ? "Войдите, чтобы перенести любимые треки."
                : "Вход в личный аккаунт пока недоступен."}
          </p>
        </div>
        {service === "spotify" && connection.oauthConfigured && !connection.accountConnected && (
          <button
            type="button"
            disabled={login.isPending}
            onClick={() => login.mutate()}
            className="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-medium text-white disabled:opacity-50"
          >
            {login.isPending ? "Открываем браузер…" : "Войти в Spotify"}
          </button>
        )}
      </div>
      {connection.canImportLibrary && (
        <p className="text-xs text-emerald-300">Импорт избранного доступен.</p>
      )}
      {service === "spotify" && !connection.oauthConfigured && (
        <p className="text-xs text-slate-400">
          Для первого входа нужно один раз настроить доступ. Обычный поиск работает без этого.
        </p>
      )}
      <SettingsDisclosure
        title={
          connection.oauthConfigured ? "Изменить параметры входа" : "Настроить доступ для входа"
        }
        description={
          connection.oauthConfigured ? "Доступ настроен" : "OAuth · для ручной настройки"
        }
      >
        <div className="flex flex-col gap-3">
          <p className="text-xs leading-relaxed text-slate-400">{connection.setupHint}</p>
          {service === "spotify" && (
            <p className="text-xs leading-relaxed text-slate-400">
              В Spotify Dashboard создайте Desktop app и добавьте адрес перенаправления
              http://127.0.0.1:8888/callback.
            </p>
          )}
          <input
            type="text"
            value={clientID}
            onChange={(event) => setClientID(event.target.value)}
            placeholder="OAuth Client ID"
            aria-label="OAuth Client ID"
            autoComplete="off"
            spellCheck={false}
            className="rounded-lg bg-black/20 px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.08]"
          />
          {needsSecret && (
            <input
              type="password"
              value={clientSecret}
              onChange={(event) => setClientSecret(event.target.value)}
              placeholder="OAuth Client Secret"
              aria-label="OAuth Client Secret"
              autoComplete="off"
              spellCheck={false}
              className="rounded-lg bg-black/20 px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:bg-white/[0.08]"
            />
          )}
          <button
            type="button"
            disabled={
              !clientID.trim() || (needsSecret && !clientSecret.trim()) || mutation.isPending
            }
            onClick={() => mutation.mutate()}
            className="self-start rounded-lg bg-[var(--app-accent)] px-4 py-2 text-sm font-medium text-white disabled:opacity-40"
          >
            {mutation.isPending ? "Сохранение…" : "Сохранить параметры"}
          </button>
          {mutation.isSuccess && (
            <p role="status" className="text-xs text-emerald-400">
              Параметры сохранены.
            </p>
          )}
          {mutation.isError && (
            <p role="alert" className="text-xs text-rose-300">
              Не удалось сохранить параметры входа.
            </p>
          )}
        </div>
      </SettingsDisclosure>
      {login.isError && (
        <p role="alert" className="text-xs text-rose-300">
          {login.error instanceof Error ? login.error.message : "Не удалось начать вход Spotify."}
        </p>
      )}
    </div>
  );
}
