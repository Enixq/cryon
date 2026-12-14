The foreground regression fixture bundles the production React playback engine,
player store, and native JavaScript bridge into a debug WebView. It renders a
small position display, not the complete production application UI. Audio/API
fixtures isolate native playback tests from external services. Phase-two audit
builds additionally run the real Go/SQLite backend using an x86 Android AAR;
the embedded-local tests exercise its actual resolver and local-file server.
Generated assets are ignored and excluded from release APKs.

After installing frontend dependencies, run from the repository root:

```powershell
node android/prepare-foreground-test.mjs
$env:CRYON_SEPARATE_TEST_APP='1'
android/gradlew.bat -p android assembleDebug assembleDebugAndroidTest
adb install -r android/app/build/outputs/apk/debug/app-debug.apk
adb install -r android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb shell am instrument -w ru.cryon.app.yandextest.test/androidx.test.runner.AndroidJUnitRunner
```

Coverage includes foreground state feedback, user pause/resume/seek/next and
source switches, notification controls connected before media loads, rating and
task removal, background radio with the screen off, LAN controls, and handoff.

Optional live audio, emulator power modes, persistence and endurance tests require
explicit instrumentation arguments; the default JUnit count includes skipped
optional methods. See [QUALITY_PHASE2.md](../../QUALITY_PHASE2.md) for their exact
scope and results. With multiple devices always pass `adb -s <serial>`.

For an isolated x86 audit AAR use Gradle's `-PcryonMobileAar=<relative AAR path>`;
do not replace the user's `app/libs/cryonmobile.aar`. The six-hour runner is
`scripts/quality-android-soak.ps1 -Seconds 21600 -Serial <serial> -RunName <unique-name> -Detached`.
It preserves device-side instrumentation across an ADB transport reconnect and
refuses to overwrite previous results. MP3 input is supplied separately at
`/data/local/tmp/cryon-phase2-music.mp3`; synthetic fixture source labels do not
prove playback from a real external provider.
