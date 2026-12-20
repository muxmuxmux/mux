# Source from the existing Core build scripts. Never installs dependencies or model files.
mux_analyzer_flags() {
    analyzer_tags=
    analyzer_go_ldflags=
    [ -n "${MUX_ANALYZER_CPU_PREFIX:-}" ] || return 0

    prefix=$MUX_ANALYZER_CPU_PREFIX
    case "$prefix" in
        /*) ;;
        *) echo "Analyzer CPU prefix must be absolute" >&2; return 1 ;;
    esac
    case "$prefix" in
        *[!a-zA-Z0-9_./-]*) echo "Analyzer CPU prefix has unsupported characters" >&2; return 1 ;;
    esac
    revision=171527522610996f5f0acf12334e185156ca8f44
    if [ ! -f "$prefix/analyzer-source-revision" ] ||
       [ "$(cat "$prefix/analyzer-source-revision")" != "$revision" ] ||
       [ ! -f "$prefix/include/llama.h" ]; then
        echo "Analyzer requires the pinned local CPU install" >&2
        return 1
    fi
    case "${MUX_ANALYZER_MODEL_SHA256:-}" in
        *[!0-9a-f]*|'') echo "Analyzer requires an approved model SHA-256" >&2; return 1 ;;
    esac
    [ "${#MUX_ANALYZER_MODEL_SHA256}" -eq 64 ] || return 1
    case "${MUX_ANALYZER_MODEL_SIZE:-}" in
        *[!0-9]*|'') echo "Analyzer requires an approved model size" >&2; return 1 ;;
    esac
    if ! [ "$MUX_ANALYZER_MODEL_SIZE" -ge 4 ] ||
       ! [ "$MUX_ANALYZER_MODEL_SIZE" -le 201326592 ]; then
        [ "$1" = android ] &&
        [ "$MUX_ANALYZER_MODEL_SIZE" = 1545303328 ] &&
        [ "$MUX_ANALYZER_MODEL_SHA256" = ac71e9e32c0bea919b409c5918f69ca74339854b0319c5065e4e9fb6d95c4852 ] || return 1
    fi
    for archive in llama ggml ggml-cpu ggml-base; do
        if [ ! -f "$prefix/lib/lib$archive.a" ] ||
           [ -e "$prefix/lib/lib$archive.dylib" ] || [ -e "$prefix/lib/lib$archive.so" ]; then
            echo "Analyzer requires local static CPU archives" >&2
            return 1
        fi
    done
    case "$1" in
        android) cxx=-lc++_static ;;
        mac) cxx=-lc++ ;;
        *) return 1 ;;
    esac
    analyzer_tags=,analyzer_llama
    analyzer_go_ldflags="-X main.analyzerApprovedSHA256=$MUX_ANALYZER_MODEL_SHA256 -X main.analyzerApprovedSize=$MUX_ANALYZER_MODEL_SIZE"
    CGO_CFLAGS="${CGO_CFLAGS:-} -I$prefix/include"
    CGO_LDFLAGS="-L$prefix/lib ${CGO_LDFLAGS:-} -lllama -lggml -lggml-cpu -lggml-base $cxx"
    export CGO_CFLAGS CGO_LDFLAGS
}
