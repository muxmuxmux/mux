#!/bin/sh
# Cross-compile mautrix bridges for android/arm64 and run them on an emulator.
# Verified 2026-11-22: macOS arm64, Go 1.27.4, NDK 27.1.12297006, AVD Medium_Phone_API_35 (arm64-v8a).
#
# Usage: build-android.sh <workdir>
#   <workdir> receives the clones; results go into <workdir>/out-*.
set -eu

WORK=${1:?workdir}
export ANDROID_NDK_HOME=${ANDROID_NDK_HOME:-$HOME/Library/Android/sdk/ndk/27.1.12297006}
BIN=$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/darwin-x86_64/bin
CC=$BIN/aarch64-linux-android29-clang
# Homebrew's cargo ignores rust-toolchain pins. Use rustup's cargo.
export PATH=$HOME/.cargo/bin:$PATH

mkdir -p "$WORK"
for r in whatsapp gmessages meta telegram signal; do
  [ -d "$WORK/mautrix-$r" ] || git clone --depth 1 -q "https://github.com/mautrix/$r" "$WORK/mautrix-$r"
done

# Pure-Go bridges: only sqlite (mattn/go-sqlite3) needs cgo. The goolm tag avoids libolm.
for r in whatsapp gmessages meta telegram; do
  (cd "$WORK/mautrix-$r" && GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC=$CC \
    go build -tags goolm -ldflags='-s -w' -o "$WORK/out-$r" "./cmd/mautrix-$r")
done

# Signal needs the Rust libsignal-ffi static lib. libsignal pins its toolchain (rust-toolchain file).
(cd "$WORK/mautrix-signal" && git submodule update --init --depth 1)
TC=$(cat "$WORK/mautrix-signal/pkg/libsignalgo/libsignal/rust-toolchain")
rustup target add --toolchain "$TC" aarch64-linux-android
(cd "$WORK/mautrix-signal/pkg/libsignalgo/libsignal" && \
  CC_aarch64_linux_android=$CC \
  CXX_aarch64_linux_android=$BIN/aarch64-linux-android29-clang++ \
  AR_aarch64_linux_android=$BIN/llvm-ar \
  CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER=$CC \
  RUSTC_WRAPPER="" cargo build -p libsignal-ffi --profile=release --target aarch64-linux-android)
(cd "$WORK/mautrix-signal" && GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC=$CC \
  CGO_LDFLAGS="-L$PWD/pkg/libsignalgo/libsignal/target/aarch64-linux-android/release" \
  go build -tags goolm -ldflags='-s -w' -o "$WORK/out-signal" ./cmd/mautrix-signal)

# Signal links against libc++_shared.so. In an APK, ship it in jniLibs/arm64-v8a.
LIBCXX=$(find "$ANDROID_NDK_HOME" -path '*aarch64-linux-android/libc++_shared.so' | head -1)

# Smoke test on a running emulator or device (adb devices).
if adb get-state >/dev/null 2>&1; then
  adb shell mkdir -p /data/local/tmp/most
  adb push "$LIBCXX" /data/local/tmp/most/
  for r in whatsapp gmessages meta telegram signal; do
    adb push "$WORK/out-$r" "/data/local/tmp/most/$r"
    adb shell "cd /data/local/tmp/most && chmod 755 $r && LD_LIBRARY_PATH=. ./$r --version && LD_LIBRARY_PATH=. ./$r -e -c $r.yaml"
  done
fi
