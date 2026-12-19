import { SOURCES } from "../sources";
import type { SourceId } from "../types";
import { ServiceIcon } from "./ServiceIcon";
import { Toggle } from "../../pages/settings/SettingsControls";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  defaultVersionPreferences,
  hasApiV1Runtime,
  musicSourcesV1,
  playbackPreferencesV1,
  setMusicSourcesV1,
  setPlaybackPreferencesV1,
  type VersionPreferences,
} from "../api/v1";

export function MusicSourcesSettings({ mode }: { mode: "services" | "versions" }) {
  const client = useQueryClient();
  const policy = useQuery({
    queryKey: ["musicSources"],
    queryFn: musicSourcesV1,
    enabled: hasApiV1Runtime(),
  });
  const preferences = useQuery({
    queryKey: ["playbackPreferences"],
    queryFn: playbackPreferencesV1,
    enabled: hasApiV1Runtime(),
  });
  const refresh = () => client.invalidateQueries();
  const sources = useMutation({ mutationFn: setMusicSourcesV1, onSuccess: refresh });
  const versions = useMutation({ mutationFn: setPlaybackPreferencesV1, onSuccess: refresh });
  const v = preferences.data?.versions ?? defaultVersionPreferences;
  const change = (value: Partial<VersionPreferences>) => {
    if (preferences.data) versions.mutate({ ...preferences.data, versions: { ...v, ...value } });
  };
  const roles = ["discovery", "playback"] as const;
  return (
    <div className="space-y-3 text-sm text-slate-300">
      {mode === "services" &&
        (policy.data ? (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-xs text-slate-400">
                <tr>
                  <th className="pb-3 font-medium">Сервис</th>
                  <th className="px-2 pb-3 text-center font-medium">Искать</th>
                  <th className="px-2 pb-3 text-center font-medium">Слушать</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/[0.06]">
                {policy.data.sources.map((source) => (
                  <tr key={source.id}>
                    <td className="py-3">
                      <div className="flex items-center gap-2">
                        {SOURCES[source.id as SourceId] && (
                          <ServiceIcon id={source.id as SourceId} size={28} badge />
                        )}
                        <span>
                          <span className="block font-medium text-white">
                            {SOURCES[source.id as SourceId]?.name ?? source.id}
                          </span>
                          {!source.ready && (
                            <span className="text-xs text-slate-500">Требует подключения</span>
                          )}
                        </span>
                      </div>
                    </td>
                    {roles.map((role) => {
                      const allowed = role !== "playback" || source.functions.includes("playback");
                      return (
                        <td
                          key={role}
                          className="px-2 text-center"
                          title={!allowed ? "Воспроизведение недоступно" : undefined}
                        >
                          {allowed ? (
                            <input
                              type="checkbox"
                              className="h-4 w-4 accent-[var(--app-accent)]"
                              aria-label={
                                (SOURCES[source.id as SourceId]?.name ?? source.id) +
                                ": " +
                                (role === "discovery" ? "поиск" : "воспроизведение")
                              }
                              checked={Boolean(policy.data?.[role][source.id])}
                              disabled={sources.isPending}
                              onChange={(event) =>
                                sources.mutate({
                                  discovery: policy.data!.discovery,
                                  playback: policy.data!.playback,
                                  [role]: {
                                    ...policy.data![role],
                                    [source.id]: event.target.checked,
                                  },
                                })
                              }
                            />
                          ) : (
                            <span className="text-slate-500">—</span>
                          )}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="text-xs text-slate-400">
            {policy.isFetching ? "Загружаем сервисы…" : "Настройки сервисов доступны в приложении."}
          </p>
        ))}
      {mode === "versions" && (
        <fieldset
          disabled={!preferences.data || versions.isPending}
          className="divide-y divide-white/[0.06]"
        >
          {(
            [
              ["preferOriginal", "Предпочитать оригинальную запись"],
              ["allowRadioEdits", "Разрешать версии для радио"],
              ["allowLive", "Разрешать концертные записи"],
              ["allowRemix", "Разрешать ремиксы"],
              ["allowOtherVariants", "Разрешать акустические и другие версии"],
            ] as const
          ).map(([key, label]) => (
            <Toggle
              key={key}
              label={label}
              checked={v[key]}
              disabled={!preferences.data || versions.isPending}
              onChange={(checked) => change({ [key]: checked })}
            />
          ))}
          <label className="flex flex-wrap items-center justify-between gap-2 py-3 text-white">
            Контент с ненормативной лексикой
            <select
              className="rounded-lg border border-white/10 bg-slate-800 p-2 text-sm"
              value={v.explicitPolicy}
              onChange={(event) =>
                change({
                  explicitPolicy: event.target.value as VersionPreferences["explicitPolicy"],
                })
              }
            >
              <option value="allow">Разрешать</option>
              <option value="avoid">По возможности исключать</option>
              <option value="only">Только подтверждённый 18+</option>
            </select>
          </label>
          <p className="pt-3 text-xs text-slate-400">
            Настройка учитывает пометки сервиса о содержании записи.
          </p>
        </fieldset>
      )}
      {(sources.isError || versions.isError || policy.isError || preferences.isError) && (
        <p role="alert" className="text-rose-300">
          Не удалось загрузить или сохранить настройки. Повторите попытку.
        </p>
      )}
    </div>
  );
}
