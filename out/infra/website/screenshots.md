# Website screenshots

Capture the actual Android screens with fictional accounts, people, and messages.
The Android debug source set declares a screenshot activity that supplies a
read-only fixture to the shared app. It runs on the Android emulator and
requires the shell's dump permission. Release builds exclude the activity.

Use a disposable ARM64 Android emulator named `mux-marketing-capture` with its
own ADB server on a non-default loopback port. Build the debug APK using the
normal Android build prerequisites.

```sh
export ANDROID_HOME="$HOME/Library/Android/sdk"
export ANDROID_USER_HOME="$(mktemp -d)"
export ANDROID_AVD_HOME="$ANDROID_USER_HOME/avd"
mkdir -p "$ANDROID_AVD_HOME"

"$ANDROID_HOME/platform-tools/adb" -P 15047 --one-device mux-marketing-no-usb start-server
"$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager" create avd \
  -n mux-marketing-capture -k 'system-images;android-35;google_apis_playstore;arm64-v8a' --device pixel_7
ADB_SERVER_SOCKET=tcp:127.0.0.1:15047 ANDROID_ADB_SERVER_PORT=15047 \
  "$ANDROID_HOME/emulator/emulator" -avd mux-marketing-capture -port 5558 \
  -no-window -no-snapshot -no-audio -no-boot-anim -no-metrics \
  -gpu swiftshader_indirect -http-proxy http://127.0.0.1:1
```

After the emulator has booted, run the capture script with `cwebp` in PATH.

```sh
deliverable/scripts/capture-website-screenshots.sh \
  15047 emulator-5558 deliverable/app/android/build/outputs/apk/debug/android-debug.apk ./site/assets
```

The script checks the emulator's name and identity before installing the APK.
It captures the inbox, a person's timeline, expanded multi-send receipts, the
calendar, and a contact profile. It saves WebP screenshots once it has confirmed
the fictional fixture text appears in each screen.
