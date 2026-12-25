#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
mode=${1:?Usage: macos-mustache-license.sh stage|verify PATH_TO_MUX_APP}
app=${2:?Expected a staged app bundle}
name=cbroglie-mustache-v1.4.2-LICENSE.txt
source="$root/licenses/texts/$name"
destination="$app/Contents/Resources/licenses/$name"
expected=c2a4e1af0e8591af8ce95d333cf4709b28b4cba727881dcf0c34a3145139c543

verify() {
    test -f "$1" && test ! -L "$1" || return 1
    actual=$(shasum -a 256 < "$1")
    test "${actual%% *}" = "$expected"
}

case "$mode" in
    stage)
        verify "$source"
        mkdir -p "$(dirname "$destination")"
        install -m 644 "$source" "$destination"
        ;;
    verify) ;;
    *) exit 2 ;;
esac
verify "$destination"
printf '%s  Contents/Resources/licenses/%s\n' "$expected" "$name"
