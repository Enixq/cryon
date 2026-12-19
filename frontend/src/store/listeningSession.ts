import type { Track } from "../shared/types";
import { recordListening, type ListeningEvent, type ListeningOrigin, type ListeningEndReason } from "../shared/api/listening";
import { listeningOutbox } from "./listeningOutbox";

// One cumulative ID per actual play. The server applies qualification and
// deduplication. Transport samples only measure time, never make taste decisions.
export class ListeningSession {
  private event: ListeningEvent | null = null;
  private previous: { position: number; at: number; playing: boolean } | null = null;
  private lastSent = 0;
  private checkpointAt = 0;
  private readonly sessionId = crypto.randomUUID();
  constructor(private send = recordListening) {}
  start(track: Track, position: number, now = performance.now(), origin: ListeningOrigin = "unknown", previousReason: ListeningEndReason = "track_change") {
    if (this.event?.track.id === track.id) return;
    this.finish("skipped", previousReason);
    this.event = {
      id: crypto.randomUUID(),
      profileId: localStorage.getItem("cryon.activeProfile") || undefined,
      sessionId: this.sessionId,
      sequence: 0,
      origin: track.djSessionId ? "dj" : track.recommendationId ? "recommendation" : origin,
      requestId: track.recommendationId,
      track,
      startedAtMs: Date.now(),
      heardMs: 0,
      durationMs: Math.round(track.duration * 1000),
      state: "playing",
      offsetMinutes: -new Date().getTimezoneOffset(),
    };
    this.previous = { position, at: now, playing: true };
    this.lastSent = 0;
    this.flush();
  }
  replaceSource(track: Track) {
    if (this.event) {
      this.event.track = { ...this.event.track, id: track.id, source: track.source };
      this.previous = null;
    }
  }
  observe(position: number, playing: boolean, duration: number, now = performance.now()) {
    const e = this.event;
    if (!e || !Number.isFinite(position)) return;
    const p = this.previous;
    if (p && p.playing && playing) {
      const elapsed = now - p.at,
        delta = (position - p.position) * 1000;
      if (
        elapsed >= 0 &&
        elapsed <= 5000 &&
        delta > 0 &&
        delta <= Math.min(5000, elapsed * 1.5 + 200)
      )
        e.heardMs += Math.min(delta, elapsed);
    }
    this.previous = { position, at: now, playing };
    if (duration > 0) e.durationMs = Math.round(duration * 1000);
    if (now - this.checkpointAt >= 1000) {
      this.checkpointAt = now;
      this.checkpoint();
    }
    const state = playing ? "playing" : "paused";
    if (e.state !== state || now - this.lastSent >= 5000) {
      e.state = state;
      this.lastSent = now;
      this.flush();
    }
  }
  finish(state: "completed" | "skipped" | "interrupted", reason: ListeningEndReason = state === "completed" ? "completed" : state === "interrupted" ? "interrupted" : "track_change") {
    if (!this.event) return;
    this.event.state = state;
    this.event.endReason = reason;
    this.flush();
    this.event = null;
    this.previous = null;
  }
  flush() {
    if (!this.event) return;
    this.checkpoint();
    if (this.send === recordListening) {
      void listeningOutbox().flush();
      return;
    }
    const snapshot = { ...this.event, heardMs: Math.round(this.event.heardMs) };
    // A later heartbeat includes the same cumulative time after a transient failure.
    void this.send(snapshot)
      .then(() => window.dispatchEvent(new Event("cryon:listening-changed")))
      .catch(() => {});
  }
  private checkpoint() {
    if (!this.event) return;
    this.event.sequence = (this.event.sequence || 0) + 1;
    if (this.send === recordListening)
      listeningOutbox().checkpoint({ ...this.event, heardMs: Math.round(this.event.heardMs) });
  }
}
