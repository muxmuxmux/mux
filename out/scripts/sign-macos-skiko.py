#!/usr/bin/env python3
"""Sign the Intel Skiko library retained inside the Apple Silicon distribution's JAR."""

from copy import copy
import hashlib
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
from zipfile import BadZipFile, ZipFile


LIBRARY = "libskiko-macos-x64.dylib"
CHECKSUM = LIBRARY + ".sha256"
JAR_SIGNATURE_ENTRY = re.compile(r"META-INF/(?:[^/]+\.(?:SF|RSA|DSA|EC)|SIG-[^/]+)", re.I)
JAR_MANIFEST = "META-INF/MANIFEST.MF"


def sign_runtime(app_files, team, signing):
    jars = list(app_files.glob("skiko-awt-runtime-macos-arm64-*.jar"))
    if len(jars) != 1 or not jars[0].is_file() or jars[0].is_symlink():
        raise ValueError("Expected one regular Apple Silicon Skiko runtime JAR")
    jar = jars[0]
    with tempfile.TemporaryDirectory(dir=jar.parent) as directory:
        scratch = Path(directory)
        replacement = scratch / jar.name
        with ZipFile(jar) as archive:
            entries = archive.infolist()
            names = set(archive.namelist())
            if len(entries) != len(names):
                raise ValueError("Skiko runtime JAR has duplicate entries")
            if not {LIBRARY, CHECKSUM} & names:
                return
            if not {LIBRARY, CHECKSUM} <= names or not re.fullmatch(b"[0-9a-f]{64}", archive.read(CHECKSUM)):
                raise ValueError("Skiko Intel library or its checksum is missing or invalid")
            manifest = archive.read(JAR_MANIFEST) if JAR_MANIFEST in names else b""
            if (any(JAR_SIGNATURE_ENTRY.fullmatch(name) for name in names)
                    or re.search(rb"^[^:\r\n]+-Digest:", manifest, re.M | re.I)):
                raise ValueError("Cannot replace a library in a signed Skiko JAR")

            library = scratch / LIBRARY
            library.write_bytes(archive.read(LIBRARY))
            architectures = subprocess.check_output(["/usr/bin/lipo", "-archs", library], text=True).split()
            if architectures != ["x86_64"]:
                raise ValueError("Expected the Skiko Intel library to be x86_64")
            subprocess.run([*signing, library], check=True)
            subprocess.run(["/usr/bin/codesign", "--verify", "--strict", library], check=True)
            details = subprocess.check_output(["/usr/bin/codesign", "--display", "--verbose=4", library],
                                              text=True, stderr=subprocess.STDOUT)
            if (f"TeamIdentifier={team}" not in details.splitlines()
                    or not re.search(r"^Authority=Developer ID Application: .+$", details, re.M)
                    or not re.search(r"^CodeDirectory .*flags=.*\bruntime\b", details, re.M)
                    or not re.search(r"^Timestamp=.+$", details, re.M)):
                raise ValueError("Skiko library lacks the expected timestamped Developer ID signature")

            signed = library.read_bytes()
            changed = {LIBRARY: signed, CHECKSUM: hashlib.sha256(signed).hexdigest().encode("ascii")}
            with ZipFile(replacement, "x") as updated:
                updated.comment = archive.comment
                for entry in entries:
                    data = changed[entry.filename] if entry.filename in changed else archive.read(entry)
                    updated.writestr(copy(entry), data)
        replacement.chmod(stat.S_IMODE(jar.stat().st_mode))
        replacement.replace(jar)


if __name__ == "__main__":
    app_files, team, *signing = sys.argv[1:]
    try:
        sign_runtime(Path(app_files), team, signing)
    except subprocess.SubprocessError:
        sys.exit("Could not sign Skiko for public notarization: Apple signing tool failed")
    except (BadZipFile, OSError, ValueError) as error:
        sys.exit(f"Could not sign Skiko for public notarization: {error}")
