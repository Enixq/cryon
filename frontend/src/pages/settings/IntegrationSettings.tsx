import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, ExternalLink, KeyRound, PlugZap, Save, Trash2 } from "lucide-react";
import {
  getIntegrationSettings,
  resetAudioMuseSettings,
  setAudioMuseSettings,
  setListenBrainzCredentials,
  setMusicBrainzSettings,
} from "../../shared/api/client";
import { Section, Toggle } from "./SettingsControls";

const DEFAULT_AUDIO_MUSE_URL = "http://127.0.0.1:8000";
const DEFAULT_FEATURES_PATH = "/api/track";
const DEFAULT_SIMILAR_PATH = "/api/similar_tracks";

function statusLabel(ready: boolean) {
  return ready ? "Подключено" : "Не подключено";
}

function statusClass(ready: boolean) {
  return ready ? "text-emerald-300" : "text-slate-400";
}

function Field({
  label,
  value,
  onChange,
  placeholder,
  type = "text",
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  type?: "text" | "password";
}) {
  return (
    <label className="flex flex-col gap-1.5 text-sm text-slate-300">
      <span>{label}</span>
      <input
        type={type}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        autoComplete="off"
        spellCheck={false}
        className="rounded-lg border border-white/10 bg-black/20 px-3 py-2.5 text-sm text-white outline-none placeholder:text-slate-500 focus:border-[var(--app-accent)]"
      />
    </label>
  );
}

function SaveButton({ pending, children }: { pending: boolean; children: string }) {
  return (
    <button
      type="submit"
      disabled={pending}
      className="inline-flex items-center gap-2 rounded-lg bg-[var(--app-accent)] px-4 py-2.5 text-sm font-medium text-white disabled:opacity-50"
    >
      <Save size={15} />
      {pending ? "Сохраняем…" : children}
    </button>
  );
}

export function IntegrationSettings() {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: ["integrationSettings"],
    queryFn: getIntegrationSettings,
    staleTime: 0,
  });
  const data = query.data;
  const [listenUser, setListenUser] = useState("");
  const [listenToken, setListenToken] = useState("");
  const [musicAuto, setMusicAuto] = useState(true);
  const [musicAgent, setMusicAgent] = useState("");
  const [audioEnabled, setAudioEnabled] = useState(false);
  const [audioUrl, setAudioUrl] = useState(DEFAULT_AUDIO_MUSE_URL);
  const [audioToken, setAudioToken] = useState("");
  const [audioFeatures, setAudioFeatures] = useState(DEFAULT_FEATURES_PATH);
  const [audioSimilar, setAudioSimilar] = useState(DEFAULT_SIMILAR_PATH);

  useEffect(() => {
    if (!data) return;
    setListenUser(data.listenBrainzUser);
    setMusicAuto(data.musicBrainzAutoEnrich);
    setMusicAgent(data.musicBrainzUserAgent);
    setAudioEnabled(data.audioMuseEnabled);
    setAudioUrl(data.audioMuseUrl || DEFAULT_AUDIO_MUSE_URL);
    setAudioFeatures(data.audioMuseFeaturesPath || DEFAULT_FEATURES_PATH);
    setAudioSimilar(data.audioMuseSimilarPath || DEFAULT_SIMILAR_PATH);
  }, [data]);

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["integrationSettings"] });
    void queryClient.invalidateQueries({ queryKey: ["integrationDiagnostics"] });
  };

  const listenMutation = useMutation({
    mutationFn: () => setListenBrainzCredentials(listenUser, listenToken),
    onSuccess: () => {
      setListenToken("");
      refresh();
    },
  });

  const musicMutation = useMutation({
    mutationFn: () => setMusicBrainzSettings(musicAuto, musicAgent),
    onSuccess: refresh,
  });

  const audioMutation = useMutation({
    mutationFn: () =>
      setAudioMuseSettings(audioEnabled, audioUrl, audioToken, audioFeatures, audioSimilar),
    onSuccess: () => {
      setAudioToken("");
      refresh();
    },
  });

  const audioResetMutation = useMutation({
    mutationFn: resetAudioMuseSettings,
    onSuccess: () => {
      setAudioEnabled(false);
      setAudioToken("");
      refresh();
    },
  });

  if (query.isLoading) {
    return <p className="text-sm text-slate-400">Загружаем настройки интеграций…</p>;
  }
  if (query.isError || !data) {
    return <p className="text-sm text-rose-300">Не удалось загрузить настройки интеграций.</p>;
  }

  return (
    <div className="flex flex-col gap-4">
      <Section
        title="ListenBrainz"
        description="Персональные рекомендации и история прослушиваний из вашего профиля."
      >
        <div className="flex items-center gap-2 text-sm">
          <CheckCircle2 size={16} className={statusClass(data.listenBrainzConfigured)} />
          <span className={statusClass(data.listenBrainzConfigured)}>
            {statusLabel(data.listenBrainzConfigured)}
          </span>
        </div>
        <form
          className="grid gap-3 sm:grid-cols-2"
          onSubmit={(event) => {
            event.preventDefault();
            listenMutation.mutate();
          }}
        >
          <Field
            label="Имя профиля ListenBrainz"
            value={listenUser}
            onChange={setListenUser}
            placeholder="например, alexander"
          />
          <Field
            label="User token"
            value={listenToken}
            onChange={setListenToken}
            placeholder={
              data.listenBrainzConfigured
                ? "Оставьте пустым, чтобы сохранить токен"
                : "Вставьте токен ListenBrainz"
            }
            type="password"
          />
          <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <SaveButton pending={listenMutation.isPending}>Сохранить ListenBrainz</SaveButton>
            <a
              href="https://listenbrainz.org/profile/"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1.5 rounded-lg bg-white/10 px-3 py-2.5 text-sm text-slate-200 hover:bg-white/15"
            >
              Где взять токен <ExternalLink size={14} />
            </a>
            {data.listenBrainzConfigured && (
              <button
                type="button"
                onClick={() => {
                  setListenUser("");
                  setListenToken("");
                  listenMutation.mutate();
                }}
                className="inline-flex items-center gap-1.5 rounded-lg bg-rose-500/10 px-3 py-2.5 text-sm text-rose-200 hover:bg-rose-500/20"
              >
                <Trash2 size={14} /> Отключить
              </button>
            )}
          </div>
        </form>
        {listenMutation.isError && (
          <p className="text-sm text-rose-300">Не удалось сохранить подключение ListenBrainz.</p>
        )}
        {listenMutation.isSuccess && (
          <p className="text-sm text-emerald-300">ListenBrainz сохранён и применён без перезапуска.</p>
        )}
        <p className="text-xs leading-relaxed text-slate-500">
          Публичная проверка работает без токена. Токен нужен для персональных рекомендаций.
        </p>
      </Section>

      <Section
        title="MusicBrainz"
        description="Автоматически уточняет идентичность треков и их метаданные."
      >
        <Toggle
          label="Автоматически обогащать метаданные"
          description="MusicBrainz не нужен для поиска и воспроизведения."
          checked={musicAuto}
          onChange={setMusicAuto}
        />
        <form
          className="flex flex-col gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            musicMutation.mutate();
          }}
        >
          <Field
            label="User-Agent, если нужен собственный"
            value={musicAgent}
            onChange={setMusicAgent}
            placeholder="Оставьте пустым для Cryon2"
          />
          <div className="flex items-center gap-3">
            <SaveButton pending={musicMutation.isPending}>Сохранить MusicBrainz</SaveButton>
            <span className="text-xs text-slate-500">API-ключ не требуется</span>
          </div>
        </form>
        {musicMutation.isError && (
          <p className="text-sm text-rose-300">Не удалось сохранить настройки MusicBrainz.</p>
        )}
        {musicMutation.isSuccess && (
          <p className="text-sm text-emerald-300">MusicBrainz сохранён и применён без перезапуска.</p>
        )}
      </Section>

      <Section
        title="AudioMuse"
        description="Встроенный анализ потоков работает автоматически. Этот раздел подключает дополнительный AudioMuse-AI runtime."
      >
        <div className="flex items-center gap-2 text-sm">
          <PlugZap size={16} className={statusClass(data.audioMuseConfigured)} />
          <span className={statusClass(data.audioMuseConfigured)}>
            {data.audioMuseConfigured ? "Компонент настроен" : "Компонент не подключён"}
          </span>
        </div>
        <Toggle
          label="Использовать внешний AudioMuse-AI"
          description="Не требуется для базового анализа. Включайте, если нужен именно внешний AudioMuse-AI runtime."
          checked={audioEnabled}
          onChange={setAudioEnabled}
        />
        <form
          className="grid gap-3 sm:grid-cols-2"
          onSubmit={(event) => {
            event.preventDefault();
            audioMutation.mutate();
          }}
        >
          <Field
            label="Адрес AudioMuse"
            value={audioUrl}
            onChange={setAudioUrl}
            placeholder={DEFAULT_AUDIO_MUSE_URL}
          />
          <Field
            label="Токен, если включена авторизация"
            value={audioToken}
            onChange={setAudioToken}
            placeholder={
              data.audioMuseConfigured
                ? "Оставьте пустым, чтобы сохранить токен"
                : "Необязательно"
            }
            type="password"
          />
          <Field
            label="Endpoint признаков"
            value={audioFeatures}
            onChange={setAudioFeatures}
            placeholder={DEFAULT_FEATURES_PATH}
          />
          <Field
            label="Endpoint похожих треков"
            value={audioSimilar}
            onChange={setAudioSimilar}
            placeholder={DEFAULT_SIMILAR_PATH}
          />
          <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <SaveButton pending={audioMutation.isPending}>Сохранить AudioMuse</SaveButton>
            <button
              type="button"
              onClick={() => audioResetMutation.mutate()}
              disabled={audioResetMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-rose-500/10 px-3 py-2.5 text-sm text-rose-200 hover:bg-rose-500/20 disabled:opacity-50"
            >
              <Trash2 size={14} /> Отключить
            </button>
          </div>
        </form>
        {(audioMutation.isError || audioResetMutation.isError) && (
          <p className="text-sm text-rose-300">
            {audioMutation.error instanceof Error
              ? audioMutation.error.message
              : "Не удалось сохранить настройки AudioMuse."}
          </p>
        )}
        {audioMutation.isSuccess && (
          <p className="text-sm text-emerald-300">AudioMuse сохранён и применён без перезапуска.</p>
        )}
        <div className="rounded-xl bg-amber-500/[0.08] p-3 text-xs leading-relaxed text-amber-100/80">
          <div className="mb-1 flex items-center gap-2 font-medium text-amber-100">
            <KeyRound size={14} /> Важно
          </div>
          Cryon хранит подключение и сам проверяет AudioMuse. В Windows-дистрибутиве runtime лежит рядом
          с Cryon и запускается автоматически. Android использует отдельный совместимый runtime,
          потому что Windows-пакет AudioMuse нельзя запускать на телефоне.
        </div>
      </Section>
    </div>
  );
}
