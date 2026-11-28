import { useEffect } from "react";
import * as App from "../../../wailsjs/go/main/App";
import { isWailsRuntime } from "../api/client";
import { useQueryClient } from "@tanstack/react-query";
import { usePlaybackSettingsStore } from "../../store/playbackSettingsStore";

/** Wake the single Go coordinator; React never starts another sync loop. */
export function useCloudLifecycle() {
  const queryClient = useQueryClient();
  useEffect(() => {
    const changed = () => {
      void queryClient.invalidateQueries();
      usePlaybackSettingsStore.setState({ hydrated: false });
      void usePlaybackSettingsStore.getState().hydrate();
    };
    let disposed = false;
    let unsubscribe: (() => void) | undefined;
    if (isWailsRuntime())
      void import("../../../wailsjs/runtime/runtime").then(({ EventsOn }) => {
        if (!disposed) unsubscribe = EventsOn("cloud:data-changed", changed);
      });
    const wake = () => {
      if (document.visibilityState !== "hidden" && isWailsRuntime())
        void App.CloudResume().catch(() => {});
    };
    wake();
    window.addEventListener("online", wake);
    window.addEventListener("focus", wake);
    window.addEventListener("cryon:foreground", wake);
    document.addEventListener("visibilitychange", wake);
    return () => {
      disposed = true;
      unsubscribe?.();
      window.removeEventListener("online", wake);
      window.removeEventListener("focus", wake);
      window.removeEventListener("cryon:foreground", wake);
      document.removeEventListener("visibilitychange", wake);
    };
  }, [queryClient]);
}
