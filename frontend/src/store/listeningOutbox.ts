import { recordListening, type ListeningEvent } from "../shared/api/listening";
import { notify } from "./notificationStore";

const KEY = "cryon.listening.outbox.v1";
const terminal = (e: ListeningEvent) => ["completed", "skipped", "interrupted"].includes(e.state);
type Pending = { event: ListeningEvent; acknowledged: number };

// This small transport journal is needed when even the embedded Go API is
// unreachable. The selected profile's browser snapshot owns this storage key.
// SQLite remains the only history and musical business-logic store.
export class ListeningOutbox {
  private pending: Record<string, Pending> = {};
  private busy = false;
  private failures = 0;
  private storageWarning = false;
  private timer?: ReturnType<typeof setTimeout>;
  constructor(
    private send = recordListening,
    private storage: Pick<Storage, "getItem" | "setItem"> = localStorage,
  ) {
    const raw = storage.getItem(KEY);
    if (raw) {
      try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
          for (const [id, value] of Object.entries(parsed)) {
            const p = value as Pending;
            if (p?.event?.id === id && Number.isFinite(p.event.heardMs) && p.event.track?.id)
              this.pending[id] = p;
          }
        }
      } catch {
        this.pending = {};
      }
      for (const p of Object.values(this.pending)) {
        if (!terminal(p.event)) {
          p.event.state = "interrupted";
          p.event.sequence = (p.event.sequence || 0) + 1;
        }
      }
      this.persist();
    }
  }
  private persist() {
    try { this.storage.setItem(KEY, JSON.stringify(this.pending)); }
    catch {
      if (!this.storageWarning) notify({ kind: "error", title: "Не удалось сохранить checkpoint", message: "Проверьте свободное место. События отправляются в локальную библиотеку, пока приложение открыто." });
      this.storageWarning = true;
    }
  }
  checkpoint(event: ListeningEvent) {
    const previous = this.pending[event.id];
    if (previous && (previous.event.sequence || 0) > (event.sequence || 0)) return;
    this.pending[event.id] = {
      event: structuredClone(event),
      acknowledged: previous?.acknowledged ?? -1,
    };
    this.persist(); // Before any asynchronous network call.
  }
  async flush() {
    if (this.busy) return;
    clearTimeout(this.timer);
    this.busy = true;
    try {
      for (const [id, p] of Object.entries(this.pending)) {
        const seq = p.event.sequence || 0;
        if (p.acknowledged >= seq) continue;
        await this.send(structuredClone(p.event));
        const latest = this.pending[id];
        if (!latest) continue;
        latest.acknowledged = Math.max(latest.acknowledged, seq);
        if (terminal(latest.event) && (latest.event.sequence || 0) <= seq) delete this.pending[id];
        this.persist();
        window.dispatchEvent(new Event("cryon:listening-changed"));
      }
      this.failures = 0;
    } catch {
      this.failures++;
      // At most six automatic retries per burst. Lifecycle events and new
      // heartbeats start a new burst; the journal is never discarded on failure.
      if (this.failures <= 6)
        this.timer = setTimeout(
          () => void this.flush(),
          Math.min(30000, 500 * 2 ** this.failures) * (0.75 + Math.random() * 0.5),
        );
    } finally {
      this.busy = false;
    }
  }
  wake = () => {
    this.failures = 0;
    void this.flush();
  };
  attach() {
    const events = ["online", "focus", "cryon:foreground", "pagehide"];
    events.forEach((e) => window.addEventListener(e, this.wake));
    document.addEventListener("visibilitychange", this.wake);
    this.wake();
    return () => {
      events.forEach((e) => window.removeEventListener(e, this.wake));
      document.removeEventListener("visibilitychange", this.wake);
      clearTimeout(this.timer);
    };
  }
}
let shared: ListeningOutbox | undefined;
export function listeningOutbox() {
  return (shared ??= new ListeningOutbox());
}
