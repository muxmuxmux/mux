#!/usr/bin/env python3
"""Prepare and publish the signed Mux release selected by GitHub Actions."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen
import zipfile


PUBLIC_REPO = "smotanacom/mux"
PLAY_PACKAGE = "app.getmux"
PLAY_SCOPE = "https://www.googleapis.com/auth/androidpublisher"
PLAY_API = f"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/{PLAY_PACKAGE}"
PUBLIC_ASSETS = ("mux-android-arm64.apk", "mux-macos-arm64.zip", "mux-source.zip")
PUBLIC_FILES = (*PUBLIC_ASSETS, "SHA256SUMS", "release-manifest.json")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def output(*command):
    return subprocess.check_output(command, text=True).strip()


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def notes_path(directory):
    path = directory / "release-notes.md"
    notes = path.read_text()
    require(
        1 <= len(notes.strip()) <= 500
        and not any(ord(char) < 32 and char not in "\n\t" for char in notes),
        "provide 1–500 characters of release notes as accepted by Play",
    )
    return notes.strip()


def validate(args):
    version = args.version if hasattr(args, "version") else None
    code = args.version_code if hasattr(args, "version_code") else None
    if version is not None:
        require(re.fullmatch(r"[1-9][0-9]*\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)", version),
                "use a release version such as 1.0.0 supported by the macOS packager")
    if code is not None:
        require(1 <= code <= 2_100_000_000, "invalid Android version code")


def prepare(args):
    require(re.fullmatch(r"[a-f0-9]{40}", args.revision), "use a full immutable SHA")
    require(output("git", "rev-parse", "HEAD") == args.revision, "checkout does not match selected revision")
    args.directory.mkdir(mode=0o700)
    (args.directory / "release-notes.md").write_text(os.environ.get("MUX_RELEASE_NOTES", ""))
    notes_path(args.directory)
    source = args.directory / "mux-source.zip"
    command = ["git", "archive", "--format=tar", args.revision + "^{tree}", "--", "LICENSE", "deliverable", "fastlane"]
    with subprocess.Popen(command, stdout=subprocess.PIPE) as git, \
            tarfile.open(fileobj=git.stdout, mode="r|") as tracked, \
            zipfile.ZipFile(source, "x") as archive:
        for member in tracked:
            if member.isdir():
                continue
            require(member.isfile(), "source contains a special filesystem entry")
            entry = zipfile.ZipInfo(member.name)
            entry.create_system = 3
            entry.external_attr = (stat.S_IFREG | (member.mode & 0o777)) << 16
            entry.file_size = member.size
            with tracked.extractfile(member) as origin, archive.open(entry, "w") as destination:
                shutil.copyfileobj(origin, destination)
    require(git.returncode == 0, "could not archive the selected source tree")
    with zipfile.ZipFile(source) as archive:
        names = set(archive.namelist())
        require(not archive.comment and {"LICENSE", "deliverable/LICENSE", "deliverable/deps.lock"} <= names,
                "invalid Corresponding Source archive")
        require(not any({"build", ".git", ".jazyk", ".env", "local.properties"} & set(Path(n).parts)
                        for n in names), "Corresponding Source contains private or generated paths")
    digest = sha256(source)
    if args.reviewed_source_sha256:
        require(re.fullmatch(r"[a-f0-9]{64}", args.reviewed_source_sha256)
                and digest == args.reviewed_source_sha256, "reviewed Corresponding Source digest differs")
    print(digest)


def assemble(args):
    assets = {name: sha256(args.directory / name) for name in PUBLIC_ASSETS}
    notes_path(args.directory)
    (args.directory / "release-manifest.json").write_text(json.dumps(
        {"version": args.version, "androidVersionCode": args.version_code, "assets": assets},
        indent=2, sort_keys=True,
    ) + "\n")
    (args.directory / "SHA256SUMS").write_text("".join(f"{digest}  {name}\n" for name, digest in assets.items()))


def verify_assets(args):
    actual = json.loads((args.directory / "release-manifest.json").read_text())
    expected = {name: sha256(args.directory / name) for name in PUBLIC_ASSETS}
    require(actual == {"version": args.version, "androidVersionCode": args.version_code, "assets": expected},
            "public staged artifacts do not match the coordinated manifest")
    require((args.directory / "SHA256SUMS").read_text()
            == "".join(f"{digest}  {name}\n" for name, digest in expected.items()), "checksum manifest mismatch")
    return {name: "sha256:" + sha256(args.directory / name) for name in PUBLIC_FILES}


def github_release(tag):
    result = subprocess.run(
        ["gh", "release", "view", tag, "--repo", PUBLIC_REPO,
         "--json", "name,body,isDraft,isPrerelease,assets"],
        capture_output=True, text=True,
    )
    if result.returncode:
        require("release not found" in result.stderr.lower(), "could not read public release state")
        return None
    return json.loads(result.stdout)


def github_check(args):
    versions = json.loads(output("gh", "api", "--paginate", "--slurp", f"repos/{PUBLIC_REPO}/releases?per_page=100"))
    wanted = tuple(map(int, args.version.split(".")))
    stable = [
        tuple(map(int, version[1:].split(".")))
        for page in versions for row in page
        if not row["draft"] and not row["prerelease"]
        and re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", version := row["tag_name"])
    ]
    require(not any(version > wanted for version in stable), "public release version would go backwards")
    with tempfile.TemporaryDirectory() as work:
        for page in versions:
            for release in page:
                if release["draft"] or release["prerelease"] or release["tag_name"] == f"v{args.version}":
                    continue
                require(re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", release["tag_name"]),
                        "unexpected tag in public downloads repository")
                manifest = Path(work) / "manifest.json"
                subprocess.run(
                    ["gh", "release", "download", release["tag_name"], "--repo", PUBLIC_REPO,
                     "--pattern", "release-manifest.json", "--output", manifest], check=True,
                )
                prior = json.loads(manifest.read_text())
                require(type(prior["androidVersionCode"]) is int and prior["androidVersionCode"] < args.version_code,
                        "direct Android version code must advance")
                manifest.unlink()
    existing = github_release(f"v{args.version}")
    if existing:
        verify_github_release(args, existing, verify_assets(args))


def verify_github_release(args, release, expected):
    require(release and release["name"] == f"Mux {args.version}"
            and release["body"].strip() == notes_path(args.directory) and not release["isPrerelease"],
            "existing public release details differ from the selected release")
    assets = {asset["name"]: asset.get("digest") for asset in release["assets"]}
    require(all(name in expected and expected[name] == digest for name, digest in assets.items()),
            "existing public release asset differs")
    require(release["isDraft"] or assets == expected, "published public release assets are incomplete")
    return assets


def publish_github(args):
    expected = verify_assets(args)
    tag, title = f"v{args.version}", f"Mux {args.version}"
    github_check(args)
    release = github_release(tag)
    if release is None:
        public_main = output("gh", "api", f"repos/{PUBLIC_REPO}/git/ref/heads/main", "--jq", ".object.sha")
        require(re.fullmatch(r"[a-f0-9]{40}", public_main), "cannot pin the public downloads repository target")
        subprocess.run(
            ["gh", "release", "create", tag, "--repo", PUBLIC_REPO, "--target", public_main, "--draft",
             "--title", title, "--notes-file", str(args.directory / "release-notes.md")], check=True,
        )
        release = github_release(tag)
    asset_digests = verify_github_release(args, release, expected)
    missing = [str(args.directory / name) for name in expected if name not in asset_digests]
    if missing:
        require(release["isDraft"], "published public release assets are incomplete")
        subprocess.run(["gh", "release", "upload", tag, "--repo", PUBLIC_REPO, *missing], check=True)
    result = github_release(tag)
    require(result and {a["name"]: a.get("digest") for a in result["assets"]} == expected, "public asset readback differs")
    if result["isDraft"]:
        subprocess.run(["gh", "release", "edit", tag, "--repo", PUBLIC_REPO, "--draft=false", "--latest"], check=True)
    require(not github_release(tag)["isDraft"], "public release did not publish")


class Play:
    def __init__(self, track):
        from google.auth.transport.requests import Request as GoogleRequest
        from google.auth.exceptions import GoogleAuthError
        from google.oauth2.service_account import Credentials

        require(track in {"internal", "qa"}, "the approved Play track must be the Internal test track")
        self.track = track
        identity = json.loads(os.environ["MUX_PLAY_SERVICE_ACCOUNT"])
        credentials = Credentials.from_service_account_info(identity, scopes=[PLAY_SCOPE])
        try:
            credentials.refresh(GoogleRequest())
        except GoogleAuthError:
            raise ValueError("could not authenticate the approved Play service account") from None
        self.token = credentials.token

    def call(self, method, path, data=None, bundle=None):
        content_type = "application/octet-stream" if bundle else "application/json"
        if bundle:
            endpoint = PLAY_API.replace("/androidpublisher/", "/upload/androidpublisher/") + path + "?uploadType=media"
            body = bundle
        else:
            endpoint = PLAY_API + path
            body = json.dumps(data).encode() if data is not None else None
        request = Request(endpoint, data=body, method=method, headers={
            "Authorization": "Bearer " + self.token,
            "Content-Type": content_type,
        })
        try:
            with urlopen(request, timeout=600 if bundle else 45) as response:
                raw = response.read()
        except HTTPError as error:
            raise ValueError(f"Play API {method} returned HTTP {error.code}") from None
        return json.loads(raw) if raw else {}

    def edit(self):
        edit = self.call("POST", "/edits", data={})["id"]
        require(re.fullmatch(r"[A-Za-z0-9._-]+", edit), "unexpected Play edit identity")
        return "/edits/" + quote(edit, safe="")

    def read_track(self, edit):
        track = self.call("GET", f"{edit}/tracks/{self.track}")
        require(track.get("track") == self.track, "authenticated Play track differs from configured track")
        return track

    def validate(self, edit, code, bundle_sha):
        track = self.read_track(edit)
        tracks = self.call("GET", f"{edit}/tracks").get("tracks", [])
        bundles = self.call("GET", f"{edit}/bundles").get("bundles", [])
        deployed = [int(v) for track_state in tracks for release in track_state.get("releases", [])
                    for v in release.get("versionCodes", [])]
        uploaded = [int(bundle["versionCode"]) for bundle in bundles]
        same = [bundle for bundle in bundles if int(bundle["versionCode"]) == code]
        existing = [release for release in track.get("releases", []) if str(code) in release.get("versionCodes", [])]
        if same:
            require(len(same) == 1 and same[0].get("sha256", "").lower() == bundle_sha
                    and len(existing) == 1 and existing[0].get("status") == "completed"
                    and max([*deployed, *uploaded, code]) == code, "Play version code is already used")
            return existing[0]
        require(not deployed and not uploaded or code > max([*deployed, *uploaded]), "Play version code must advance")
        return None


def play_release(args):
    service = Play(os.environ["MUX_PLAY_INTERNAL_TRACK"])
    bundle = args.directory / "mux-play.aab"
    release_notes = [{"language": "en-US", "text": notes_path(args.directory)}]
    published = {"name": f"Mux {args.version}", "versionCodes": [str(args.version_code)],
                 "status": "completed", "releaseNotes": release_notes}
    digest = sha256(bundle)
    edit = service.edit()
    keep = False
    try:
        existing = service.validate(edit, args.version_code, digest)
        if existing:
            require(existing.get("releaseNotes") == release_notes and existing.get("name") == published["name"],
                    "existing Play release notes or title differ")
            print("Verified existing Internal testing release")
            return
        if args.command == "check-play":
            print("Verified authenticated Internal track and unused advancing version code")
            return
        uploaded = service.call("POST", edit + "/bundles", bundle=bundle.read_bytes())
        require(int(uploaded["versionCode"]) == args.version_code and uploaded.get("sha256", "").lower() == digest,
                "uploaded App Bundle version or digest differs")
        service.call("PUT", f"{edit}/tracks/{service.track}", data={"track": service.track, "releases": [published]})
        service.call("POST", edit + ":validate", data={})
        # Leave a potentially committed edit untouched if the commit result is uncertain.
        keep = True
        service.call("POST", edit + ":commit", data={})
    finally:
        if not keep:
            service.call("DELETE", edit)
    readback = service.edit()
    try:
        require(service.validate(readback, args.version_code, digest) is not None, "Play did not read back the deployed bundle")
    finally:
        service.call("DELETE", readback)
    print("Verified Play Internal testing release", args.version_code)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    command_handlers = {
        "prepare": prepare, "assemble": assemble, "check-github": github_check, "publish-github": publish_github,
        "check-play": play_release, "publish-play": play_release,
    }
    for name in command_handlers:
        command = commands.add_parser(name)
        command.add_argument("--version", required=True)
        command.add_argument("--version-code", type=int, required=True)
        command.add_argument("--directory", type=Path, required=True)
    commands.choices["prepare"].add_argument("--revision", required=True)
    commands.choices["prepare"].add_argument("--reviewed-source-sha256", default="")
    args = parser.parse_args()
    try:
        validate(args)
        command_handlers[args.command](args)
    except (KeyError, OSError, ValueError, subprocess.SubprocessError) as error:
        # Avoid serializing credential objects, request URLs or remote response contents.
        parser.exit(1, f"Release stopped: {error}\n" if type(error) is ValueError else
                    f"Release stopped: {type(error).__name__}\n")


if __name__ == "__main__":
    main()
