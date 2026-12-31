#!/usr/bin/env python3
"""Typecheck the two offline Analyzer probes using installed SDKs and cached AARs."""

import argparse
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile


def cached_file(cache, group, artifact, version, extension="jar"):
    matches = sorted((cache / group / artifact / version).glob(
        f"*/{artifact}-{version}.{extension}"
    ))
    if len(matches) != 1:
        raise SystemExit(f"Expected one cached {artifact}:{version} {extension}")
    return matches[0]


def check_android(root, cache, android_jar):
    if not android_jar.is_file():
        raise SystemExit("Supply an installed Android SDK android.jar")

    def kotlin(artifact, version="2.2.21"):
        return cached_file(cache, "org.jetbrains.kotlin", f"kotlin-{artifact}", version)

    coroutines = cached_file(
        cache, "org.jetbrains.kotlinx", "kotlinx-coroutines-core-jvm", "1.10.2"
    )
    annotations = cached_file(cache, "org.jetbrains", "annotations", "23.0.0")
    compiler = [
        kotlin("compiler-embeddable"), kotlin("stdlib"), kotlin("script-runtime"),
        kotlin("reflect", "1.6.10"), kotlin("daemon-embeddable"), coroutines, annotations,
    ]
    env = os.environ.copy()
    env.pop("JAVA_TOOL_OPTIONS", None)
    probe = root / (
        "app/shared/src/androidStandard/kotlin/io/most/shared/AnalyzerNanoProbe.kt"
    )
    with tempfile.TemporaryDirectory(prefix="mux-analyzer-probe-") as scratch:
        workspace = Path(scratch)
        runtime = [kotlin("stdlib"), coroutines, annotations, android_jar]
        for artifact in ("genai-common", "genai-prompt"):
            aar = cached_file(cache, "com.google.mlkit", artifact, "1.0.0-beta4", "aar")
            jar = workspace / f"{artifact}.jar"
            with zipfile.ZipFile(aar) as archive:
                jar.write_bytes(archive.read("classes.jar"))
            runtime.append(jar)
        subprocess.run([
            "java", "-Xmx512m", "-cp", os.pathsep.join(map(str, compiler)),
            "org.jetbrains.kotlin.cli.jvm.K2JVMCompiler",
            "-no-stdlib", "-no-reflect", "-jvm-target", "17",
            "-classpath", os.pathsep.join(map(str, runtime)),
            "-d", str(workspace / "classes"), str(probe),
        ], check=True, env=env)
    print("Android Standard: cached GenAI beta4 probe typechecked")


def check_mac(root, sdk):
    with tempfile.TemporaryDirectory(prefix="mux-analyzer-weaklink-") as scratch:
        library = Path(scratch) / "libanalyzer-probe.dylib"
        subprocess.run([
            "xcrun", "swiftc", "-swift-version", "5", "-target", "arm64-apple-macos13.0",
            "-sdk", str(sdk), "-emit-library",
            "-Xlinker", "-weak_framework", "-Xlinker", "FoundationModels",
            "-o", str(library), str(root / "mac/tests/AnalyzerFoundationModelsProbe.swift"),
        ], check=True)
        commands = subprocess.check_output(
            ["xcrun", "otool", "-l", str(library)], text=True
        )
        model = [part for part in commands.split("Load command ")
                 if "FoundationModels.framework" in part]
        if len(model) != 1 or "LC_LOAD_WEAK_DYLIB" not in model[0]:
            raise SystemExit("FoundationModels was not solely weak-linked")
    print("macOS: probe links FoundationModels weakly with macOS 13 deployment target")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--android-jar", type=Path, required=True)
    parser.add_argument("--mac-sdk", type=Path, required=True)
    parser.add_argument("--maven-cache", type=Path,
                        default=Path.home() / ".gradle/caches/modules-2/files-2.1")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    check_android(root, args.maven_cache, args.android_jar)
    check_mac(root, args.mac_sdk)


if __name__ == "__main__":
    main()
