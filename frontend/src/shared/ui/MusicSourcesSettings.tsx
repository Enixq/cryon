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

export function MusicSourcesSettings() {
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
  return (
    <div className="my-3 space-y-4 rounded-xl border border-white/10 p-3 text-sm text-slate-300">
      <p className="font-semibold text-white">Музыкальный поиск и воспроизведение</p>
      <p className="text-xs text-slate-400">
        Поиск изучает каталоги. Воспроизведение ищет доступный поток выбранной записи. Эти настройки
        независимы.
      </p>
      {policy.data && (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr>
                <th>Источник</th>
                <th>Поиск</th>
                <th>Воспроизведение</th>
              </tr>
            </thead>
            <tbody>
              {policy.data.sources.map((s) => (
                <tr key={s.id} title={s.limitation} className="border-t border-white/5">
                  <td className="py-2">
                    {s.id}
                    <span className="block text-slate-500">
                      {s.ready ? "доступен для запросов" : "нужно подключение"}
                    </span>
                    <span className="block max-w-xs text-slate-500">{s.limitation}</span>
                  </td>
                  {(["discovery", "playback"] as const).map((role) => (
                    <td key={role}>
                      <input
                        type="checkbox"
                        aria-label={`${s.id}: ${role === "discovery" ? "поиск" : "воспроизведение"}`}
                        checked={!!policy.data?.[role][s.id]}
                        disabled={
                          sources.isPending ||
                          (role === "playback" && !s.functions.includes("playback"))
                        }
                        onChange={(e) =>
                          sources.mutate({
                            discovery: policy.data!.discovery,
                            playback: policy.data!.playback,
                            [role]: { ...policy.data![role], [s.id]: e.target.checked },
                          })
                        }
                      />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <fieldset disabled={!preferences.data || versions.isPending} className="space-y-2">
        <legend className="mb-2 font-semibold text-white">Версии композиций</legend>
        {(
          [
            ["preferOriginal", "Предпочитать Original / Uncensored"],
            ["allowRadioEdits", "Разрешать Radio Edit"],
            ["allowLive", "Разрешать Live"],
            ["allowRemix", "Разрешать Remix"],
            ["allowOtherVariants", "Разрешать Acoustic, Remaster и другие версии"],
          ] as const
        ).map(([key, label]) => (
          <label key={key} className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={v[key]}
              onChange={(e) => change({ [key]: e.target.checked })}
            />
            {label}
          </label>
        ))}
        <label className="flex items-center justify-between gap-2">
          Explicit / 18+
          <select
            className="rounded bg-slate-800 p-2"
            value={v.explicitPolicy}
            onChange={(e) =>
              change({ explicitPolicy: e.target.value as VersionPreferences["explicitPolicy"] })
            }
          >
            <option value="allow">Разрешать</option>
            <option value="avoid">Исключать известный Explicit</option>
            <option value="only">Только подтверждённый Explicit</option>
          </select>
        </label>
        <p className="text-xs text-slate-500">
          Explicit не означает Original. Unknown означает, что источник не подтвердил версию или
          рейтинг контента.
        </p>
      </fieldset>
      {(sources.isError || versions.isError || policy.isError || preferences.isError) && (
        <p role="alert" className="text-rose-300">
          Не удалось загрузить или сохранить настройки. Повторите попытку.
        </p>
      )}
    </div>
  );
}
