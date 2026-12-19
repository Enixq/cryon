import { describe, expect, it } from "vitest";
import { snapshotSession, restoreSession } from "./usePlayerPersistence";
import { usePlayerStore } from "../../store/playerStore";
import type { Track } from "../types";

describe("durable player session", () => {
  it("retains the current track beyond the first 200 rows and restores paused at its position", () => {
    const queue: Track[] = Array.from({length: 400},(_,i)=>({id:`local:${i}`,source:"local",title:`Track ${i}`,artist:"Artist",duration:180,accent:"violet"}));
    const saved = snapshotSession({...usePlayerStore.getState(),queue,currentIndex:310,progress:72,isPlaying:true,radio:true,flowSessionId:"flow"});
    expect(saved.queue[saved.currentIndex].id).toBe("local:310");
    const restored = restoreSession(JSON.stringify(saved));
    expect(restored.isPlaying).toBe(false);
    expect(restored.progress).toBe(72);
    expect(restored.seekTarget).toBe(72);
    expect(restored.flowSessionId).toBe("flow");
    expect(restored.radio).toBe(true);
  });
  it("rejects corrupt queue entries and reads legacy sessions", () => {
    expect(restoreSession('{"queue":[null],"currentIndex":0}')).toEqual({});
    const track: Track={id:"local:one",title:"One",artist:"Artist",source:"local",duration:100,accent:"violet"};
    expect(restoreSession(JSON.stringify({queue:[track],currentIndex:0}))).toMatchObject({progress:0,isPlaying:false});
  });
});
