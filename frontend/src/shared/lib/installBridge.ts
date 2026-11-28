// Side-effect модуль: ставит локальный HTTP-мост Android как можно раньше.
//
// Импортируется ПЕРВЫМ в main.tsx, потому что некоторые модули (например
// store/playerStore) читают isWailsRuntime() уже на этапе загрузки. ES-импорты
// вычисляются в порядке объявления, поэтому этот модуль отрабатывает до импорта
// App и его зависимостей — и window.go/window.runtime уже готовы. На десктопе и
// без внедрённого Android origin — no-op.
import { installHttpBridge } from "./httpBridge";

try {
  if (typeof window !== "undefined" && !localStorage.getItem("cryon.cloudOnly.v1")) {
    for (const key of [
      "cryon.server.baseUrl",
      "cryon.device.preferLAN",
      "cryon.device.cloudConnectActive",
    ])
      localStorage.removeItem(key);
    localStorage.setItem("cryon.cloudOnly.v1", "1");
  }
} catch {
  /* Storage may be unavailable in a restricted WebView. */
}
installHttpBridge();
