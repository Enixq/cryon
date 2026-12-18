import { UserRound } from "lucide-react";
import { CloudProfiles } from "../shared/ui/CloudProfiles";
import { PageHeader } from "../shared/ui/PageHeader";

/** Профиль вынесен из общего экрана настроек, чтобы служебные действия не
 * конкурировали с настройками источников и воспроизведения. */
export function ProfilePage() {
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6 py-2">
      <PageHeader title="Профиль" subtitle="Локальный профиль, облачная синхронизация и устройства" icon={UserRound} />
      <CloudProfiles />
    </div>
  );
}

export default ProfilePage;
