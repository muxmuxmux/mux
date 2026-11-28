#!/bin/sh
# Build a local ad-hoc signed Apple Silicon app image.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
output="$root/build/macos"
app="$root/app/desktop/build/compose/binaries/main/app/mux.app"
[ "$(uname -sm)" = "Darwin arm64" ] || { echo "Use an Apple Silicon Mac."; exit 1; }
export JAVA_HOME=$(/usr/libexec/java_home -v 21)
export ANDROID_HOME=${ANDROID_HOME:-"$HOME/Library/Android/sdk"}
mkdir -p "$output"
MUX_MACOS_LIBSIGNAL_CACHE=${MUX_MACOS_LIBSIGNAL_CACHE:-"$HOME/Library/Caches/mux/libsignal-ffi"} \
    "$root/scripts/build-libsignal.sh" host

(cd "$root/core" && CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0 \
    CGO_CFLAGS=-mmacosx-version-min=13.0 CGO_LDFLAGS=-mmacosx-version-min=13.0 \
    go build -tags 'goolm sqlite_fts5' -buildmode=c-shared -o "$output/libmost.dylib" ./libmost)
install_name_tool -id @rpath/libmost.dylib "$output/libmost.dylib"
xcrun swiftc -swift-version 5 -target arm64-apple-macos13.0 \
    -import-objc-header "$output/libmost.h" -L "$output" -lmost \
    -Xlinker -rpath -Xlinker @executable_path -o "$output/mux-host" "$root/mac/Host.swift" \
    "$root/mac/MacContactsSource.swift" "$root/mac/MacCalendarSource.swift" \
    "$root/mac/MacMessagesSource.swift" "$root/mac/MacSystemSources.swift"

xcrun swiftc -swift-version 5 -target arm64-apple-macos13.0 \
    -o "$output/mux-auth" "$root/mac/CookieAuth.swift"

(cd "$root/app" && ./gradlew --no-daemon --max-workers=2 -PmuxDesktopOnly :desktop:createDistributable)
/usr/libexec/PlistBuddy -c 'Set :NSContactsUsageDescription Import your system contacts into mux when you enable Contacts.' "$app/Contents/Info.plist" ||
    /usr/libexec/PlistBuddy -c 'Add :NSContactsUsageDescription string Import your system contacts into mux when you enable Contacts.' "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Set :NSCalendarsUsageDescription Read your system calendars in mux when you enable Calendar.' "$app/Contents/Info.plist" ||
    /usr/libexec/PlistBuddy -c 'Add :NSCalendarsUsageDescription string Read your system calendars in mux when you enable Calendar.' "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Set :NSCalendarsFullAccessUsageDescription Read your system calendars in mux when you enable Calendar. Mux leaves editing to Calendar.' "$app/Contents/Info.plist" ||
    /usr/libexec/PlistBuddy -c 'Add :NSCalendarsFullAccessUsageDescription string Read your system calendars in mux when you enable Calendar. Mux leaves editing to Calendar.' "$app/Contents/Info.plist"
mkdir -p "$app/Contents/Library/LaunchAgents"
cp "$output/mux-host" "$output/mux-auth" "$output/libmost.dylib" "$app/Contents/MacOS/"
cp "$root/mac/io.most.desktop.host.plist" "$app/Contents/Library/LaunchAgents/"
codesign --force --sign - "$app/Contents/MacOS/libmost.dylib"
codesign --force --sign - "$app/Contents/MacOS/mux-host"
codesign --force --sign - "$app/Contents/MacOS/mux-auth"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
echo "$app"
