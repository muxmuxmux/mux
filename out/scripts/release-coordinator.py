#!/usr/bin/env python3
"""Prepare and publish the signed Mux release selected by GitHub Actions."""

import argparse
import hashlib
from http.client import HTTPException
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import stat
import subprocess
import tarfile
import tempfile
import time
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen
import zipfile


PUBLIC_REPO = "muxmuxmux/mux"
REPOSITORY_ID = 1468176263
PLAY_PACKAGE = "app.getmux"
PLAY_SCOPE = "https://www.googleapis.com/auth/androidpublisher"
PLAY_API = f"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/{PLAY_PACKAGE}"
PUBLIC_ASSETS = ("mux-android-arm64.apk", "mux-macos-arm64.zip", "mux-source.zip")
ANDROID_ONLY = "android"
PAIRED = "android-macos"
RELEASE_ASSETS = {ANDROID_ONLY: ("mux-android-arm64.apk", "mux-source.zip"), PAIRED: PUBLIC_ASSETS}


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


# Corresponding Source includes the existing app distribution and its store metadata.
# The website and infrastructure are repository neighbors, outside the release archive.
SOURCE_PATHS = {
    "out": ("LICENSE", *(f"out/{part}" for part in (
        ".gitignore", "COPYRIGHT", "LICENSE", "NOTICE", "app", "brand", "core", "deps.lock",
        "fastlane", "fdroid", "licenses", "mac", "scripts",
    ))),
    "deliverable": ("LICENSE", "deliverable", "fastlane"),
}


def source_layout(revision):
    files = set(output("git", "ls-tree", "--name-only", revision, "--", *SOURCE_PATHS).splitlines())
    require(len(files) == 1, "revision must contain exactly one application source layout")
    return files.pop()


def prepare(args):
    require(re.fullmatch(r"[a-f0-9]{40}", args.revision), "use a full immutable SHA")
    require(output("git", "rev-parse", "HEAD") == args.revision, "checkout does not match selected revision")
    args.directory.mkdir(mode=0o700)
    (args.directory / "release-notes.md").write_text(
        getattr(args, "release_notes", os.environ.get("MUX_RELEASE_NOTES", "")))
    notes_path(args.directory)
    source = args.directory / "mux-source.zip"
    layout = source_layout(args.revision)
    paths = SOURCE_PATHS[layout]
    if output("git", "ls-tree", "--name-only", args.revision, "--", "prompts") == "prompts":
        paths = (*paths, "prompts")
    command = ["git", "archive", "--format=tar", args.revision + "^{tree}", "--", *paths]
    try:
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
    except tarfile.TarError:
        # A Git failure ends the stream early, so the reader notices it before the exit status.
        raise ValueError("could not archive the selected source tree") from None
    require(git.returncode == 0, "could not archive the selected source tree")
    with zipfile.ZipFile(source) as archive:
        check_prompts = runpy.run_path(str(Path(__file__).with_name("sync-prompts.py")))["check_archive"]
        check_prompts(archive)
        names = set(archive.namelist())
        require(not archive.comment and {"LICENSE", f"{layout}/LICENSE", f"{layout}/deps.lock"} <= names,
                "invalid Corresponding Source archive")
        require(not any(n.startswith(("out/site/", "out/infra/")) for n in names),
                "Corresponding Source contains site or infrastructure paths")
        require(not any({"build", ".git", ".jazyk", ".env", "local.properties"} & set(Path(n).parts)
                        for n in names), "Corresponding Source contains private or generated paths")
    digest = sha256(source)
    if args.reviewed_source_sha256:
        require(re.fullmatch(r"[a-f0-9]{64}", args.reviewed_source_sha256)
                and digest == args.reviewed_source_sha256, "reviewed Corresponding Source digest differs")
    return digest


def unique_json_object(pairs):
    unique = dict(pairs)
    require(len(unique) == len(pairs), "duplicate fields in release verification JSON")
    return unique


def staged_manifest(args):
    names = RELEASE_ASSETS[getattr(args, "platforms", PAIRED)]
    assets = {name: sha256(args.directory / name) for name in names}
    proof_path = args.directory / "mux-android-verification.json"
    require(proof_path.is_file(), "Android APK verification record is missing")
    proof = json.loads(proof_path.read_text(), object_pairs_hook=unique_json_object)
    require(isinstance(proof, dict), "invalid Android APK verification record")
    cert = proof.get("androidSigningCertSha256")
    require(isinstance(cert, str) and re.fullmatch(r"[a-f0-9]{64}", cert),
            "Android APK verification record has no valid signing certificate")
    identity = {
        "androidPackage": "io.most.app",
        "androidVariant": "release",
        "androidSigningCertSha256": cert,
        "version": args.version,
        "androidVersionCode": args.version_code,
    }
    require(type(proof.get("androidVersionCode")) is int and proof == {
        **identity, "apkSha256": assets["mux-android-arm64.apk"], "sourceSha256": assets["mux-source.zip"],
    }, "Android APK verification record does not match the staged package, variant, version, APK or source")
    return {**identity, "assets": assets}


def assemble(args):
    manifest = staged_manifest(args)
    notes_path(args.directory)
    (args.directory / "release-manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
    (args.directory / "SHA256SUMS").write_text(
        "".join(f"{digest}  {name}\n" for name, digest in manifest["assets"].items()))


def verify_assets(args):
    manifest_bytes = (args.directory / "release-manifest.json").read_bytes()
    actual = json.loads(manifest_bytes, object_pairs_hook=unique_json_object)
    expected = staged_manifest(args)
    require(actual == expected and type(actual["androidVersionCode"]) is int,
            "public staged artifacts do not match the coordinated manifest")
    checksums = (args.directory / "SHA256SUMS").read_bytes()
    require(checksums == "".join(f"{digest}  {name}\n" for name, digest in expected["assets"].items()).encode(),
            "checksum manifest mismatch")
    return {name: "sha256:" + digest for name, digest in {
        **expected["assets"], "SHA256SUMS": hashlib.sha256(checksums).hexdigest(),
        "release-manifest.json": hashlib.sha256(manifest_bytes).hexdigest(),
    }.items()}


def github_releases():
    pages = json.loads(output("gh", "api", "--paginate", "--slurp", f"repos/{PUBLIC_REPO}/releases?per_page=100"))
    return [release for page in pages for release in page]


def selected_release(releases, tag):
    matches = [release for release in releases if release["tag_name"] == tag]
    require(len(matches) <= 1, "public release tag is ambiguous")
    return matches[0] if matches else None


def github_check(args, tag, releases=None):
    if releases is None:
        releases = github_releases()
    wanted = tuple(map(int, args.version.split(".")))
    with tempfile.TemporaryDirectory() as work:
        for release in releases:
            old_tag = release["tag_name"]
            if release["draft"] or release["prerelease"] or old_tag == tag:
                continue
            require(re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", old_tag), "unexpected tag in public downloads repository")
            require(tuple(map(int, old_tag[1:].split("."))) < wanted, "public release version would go backwards")
            manifest = Path(work) / "manifest.json"
            subprocess.run(
                ["gh", "release", "download", old_tag, "--repo", PUBLIC_REPO,
                 "--pattern", "release-manifest.json", "--output", manifest], check=True,
            )
            prior = json.loads(manifest.read_text())
            require(type(prior["androidVersionCode"]) is int and prior["androidVersionCode"] < args.version_code,
                    "direct Android version code must advance")
            manifest.unlink()
    return selected_release(releases, tag)


def verify_github_release(args, release, expected):
    require(release and release["tag_name"] == f"v{args.version}"
            and type(release["id"]) is int and release["id"] > 0 and release["name"] == f"Mux {args.version}"
            and (release["body"] or "").strip() == notes_path(args.directory) and not release["prerelease"],
            "existing public release details differ from the selected release")
    assets = {asset["name"]: asset.get("digest") for asset in release["assets"]}
    require(len(assets) == len(release["assets"]), "duplicate assets in public release")
    require(all(name in expected and expected[name] == digest for name, digest in assets.items()),
            "existing public release asset differs")
    require(all(asset["state"] == "uploaded" for asset in release["assets"]), "public release asset is not uploaded")
    require(release["draft"] or assets == expected, "published public release assets are incomplete")
    return assets


def verified_source_commit(args):
    repo_url = f"repos/{PUBLIC_REPO}"
    repo = json.loads(output("gh", "api", repo_url))
    require(repo["full_name"] == PUBLIC_REPO and repo["id"] == REPOSITORY_ID and repo["private"] is False,
            "publication repository does not match the verified public transfer destination")
    ref = json.loads(output("gh", "api", f"{repo_url}/git/ref/tags/source-v{args.version}"))["object"]
    sha = ref["sha"]
    require(ref["type"] == "commit" and re.fullmatch(r"[a-f0-9]{40}", sha),
            "reviewed source tag must point directly to a commit")
    commit = json.loads(output("gh", "api", f"{repo_url}/git/commits/{sha}"))
    require(commit["sha"] == sha and not commit["parents"], "reviewed source commit must have no parents")
    require(commit.get("verification", {}).get("verified") is True, "reviewed source commit is not GitHub-verified")
    tree = json.loads(output("gh", "api", f"{repo_url}/git/trees/{commit['tree']['sha']}?recursive=1"))
    require(not tree["truncated"], "reviewed source tree listing is incomplete")
    files = {}
    for item in tree["tree"]:
        if item["type"] == "tree":
            continue
        require(item["type"] == "blob" and item["mode"] in ("100644", "100755") and item["path"] not in files,
                "reviewed source tree contains an unexpected entry")
        files[item["path"]] = (item["mode"], item["sha"])

    with zipfile.ZipFile(args.directory / "mux-source.zip") as archive:
        entries = archive.infolist()
        require(len(entries) == len(files) and set(archive.namelist()) == files.keys(),
                "reviewed source tag paths differ from the release ZIP")
        for entry in entries:
            mode = entry.external_attr >> 16
            require(stat.S_ISREG(mode), "reviewed source ZIP contains a non-file entry")
            digest = hashlib.sha1(f"blob {entry.file_size}\0".encode())
            with archive.open(entry) as data:
                for block in iter(lambda: data.read(1024 * 1024), b""):
                    digest.update(block)
            expected_mode = "100755" if mode & stat.S_IXUSR else "100644"
            require(files[entry.filename] == (expected_mode, digest.hexdigest()),
                    "reviewed source tag contents or executable modes differ from the release ZIP")
    return sha


def check_release_tag(tag, source, *, required=False):
    ref = f"refs/tags/{tag}"
    actual = output("git", "ls-remote", "--refs", f"https://github.com/{PUBLIC_REPO}.git", ref)
    require(actual == f"{source}\t{ref}" or (not required and not actual),
            "release tag does not point to the reviewed source-only commit")


def github_draft(args, expected, release, source):
    tag = f"v{args.version}"
    check_release_tag(tag, source)
    if release is None:
        subprocess.run(
            ["gh", "release", "create", tag, "--repo", PUBLIC_REPO, "--target", source, "--draft",
             "--title", f"Mux {args.version}", "--notes-file", str(args.directory / "release-notes.md")], check=True,
        )
        release = selected_release(github_releases(), tag)
    asset_digests = verify_github_release(args, release, expected)
    require(release["draft"] and release["target_commitish"] == source,
            "GitHub draft must target the reviewed source-only commit")
    missing = [str(args.directory / name) for name in expected if name not in asset_digests]
    if missing:
        subprocess.run(["gh", "release", "upload", tag, "--repo", PUBLIC_REPO, *missing], check=True)
    # The unchanged title proves Contents write access, even on a complete draft from an earlier run.
    # Send the intended draft state and tag explicitly so GitHub preserves the draft's binding.
    result = json.loads(output("gh", "api", "--method", "PATCH", f"repos/{PUBLIC_REPO}/releases/{release['id']}",
                               "-F", "draft=true", "-f", f"name={release['name']}",
                               "-f", f"tag_name={tag}", "-f", f"target_commitish={source}"))
    verify_github_draft(args, expected, release["id"], result)
    require(result["target_commitish"] == source, "GitHub draft target changed")
    return release["id"]


def verify_github_draft(args, expected, release_id, release):
    require(verify_github_release(args, release, expected) == expected
            and release["id"] == release_id and release["draft"], "verified GitHub draft changed")


def publish_github(args, expected, release_id, source):
    tag = f"v{args.version}"
    check_release_tag(tag, source)
    current = json.loads(output("gh", "api", f"repos/{PUBLIC_REPO}/releases/{release_id}"))
    require(verify_github_release(args, current, expected) == expected and current["id"] == release_id
            and current["target_commitish"] == source,
            "GitHub draft assets changed before publication")
    if current["draft"]:
        result = json.loads(output("gh", "api", "--method", "PATCH", f"repos/{PUBLIC_REPO}/releases/{release_id}",
                                   "-F", "draft=false", "-f", "make_latest=true",
                                   "-f", f"tag_name={tag}", "-f", f"target_commitish={source}"))
        require(verify_github_release(args, result, expected) == expected
                and result["id"] == release_id and not result["draft"], "GitHub publication did not read back")
    check_release_tag(tag, source, required=True)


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
        except HTTPException:
            # A malformed or truncated reply says nothing about whether Play applied the request.
            raise ValueError(f"Play API {method} reply was unreadable") from None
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


def same_play_release(existing, wanted):
    if not existing:
        return False
    require(all(existing.get(key) == value for key, value in wanted.items()),
            "existing Play release details differ")
    return True


def read_play(service, code, digest, wanted):
    edit = service.edit()
    try:
        return same_play_release(service.validate(edit, code, digest), wanted)
    finally:
        service.call("DELETE", edit)


def publish_play(service, code, bundle, digest, wanted):
    edit = service.edit()
    commit_attempted = False
    commit_failed = False
    try:
        if same_play_release(service.validate(edit, code, digest), wanted):
            return
        uploaded = service.call("POST", edit + "/bundles", bundle=bundle.read_bytes())
        require(int(uploaded["versionCode"]) == code and uploaded.get("sha256", "").lower() == digest,
                "uploaded App Bundle version or digest differs")
        service.call("PUT", f"{edit}/tracks/{service.track}", data={"track": service.track, "releases": [wanted]})
        service.call("POST", edit + ":validate", data={})
        commit_attempted = True
        try:
            service.call("POST", edit + ":commit", data={})
        except (OSError, ValueError):
            # The request may have committed before its response was lost. Reconcile the
            # authenticated track rather than issuing a second upload or commit.
            commit_failed = True
    finally:
        if not commit_attempted:
            service.call("DELETE", edit)
    for delay in (0, 1, 2):
        if delay:
            time.sleep(delay)
        try:
            if read_play(service, code, digest, wanted):
                return
        except OSError:
            # The outage that lost the commit response can also hide the track from this read.
            continue
    if commit_failed:
        raise ValueError("Play commit is unconfirmed; retry the same publish job after checking the track")
    raise ValueError("Play did not read back the deployed bundle")


def publish(args):
    expected = verify_assets(args)
    source = verified_source_commit(args)
    tag = f"v{args.version}"
    prior = github_check(args, tag)
    check_release_tag(tag, source, required=bool(prior and not prior["draft"]))
    if prior:
        verify_github_release(args, prior, expected)
    service = Play(os.environ["MUX_PLAY_INTERNAL_TRACK"])
    bundle = args.directory / "mux-play.aab"
    digest = sha256(bundle)
    wanted = {"name": f"Mux {args.version}", "versionCodes": [str(args.version_code)],
              "status": "completed", "releaseNotes": [{"language": "en-US", "text": notes_path(args.directory)}]}
    play_done = read_play(service, args.version_code, digest, wanted)
    if prior and not prior["draft"]:
        require(play_done, "GitHub release is already public but the exact Play release is missing")
        print("Verified existing GitHub and Play Internal releases")
        return
    draft = github_draft(args, expected, prior, source)
    print("Verified complete GitHub draft and Contents write permission", flush=True)
    if not play_done:
        publish_play(service, args.version_code, bundle, digest, wanted)
    print("Verified Play Internal testing release", args.version_code, flush=True)
    publish_github(args, expected, draft, source)
    print("Verified public GitHub release", tag)


def publish_github_only(args):
    expected = verify_assets(args)
    source = verified_source_commit(args)
    tag = f"v{args.version}"
    prior = github_check(args, tag)
    check_release_tag(tag, source, required=bool(prior and not prior["draft"]))
    if prior and not prior["draft"]:
        verify_github_release(args, prior, expected)
        print("Verified existing public GitHub release", tag)
        return
    draft = github_draft(args, expected, prior, source)
    publish_github(args, expected, draft, source)
    print("Verified public GitHub release", tag)


def signed_public_main(revision):
    repo_url = f"repos/{PUBLIC_REPO}"
    repo = json.loads(output("gh", "api", repo_url))
    require(repo.get("id") == REPOSITORY_ID and repo.get("full_name") == PUBLIC_REPO
            and repo.get("private") is False and repo.get("default_branch") == "main",
            "release requires the verified public default branch")
    main = json.loads(output("gh", "api", f"{repo_url}/git/ref/heads/main"))["object"]
    require(main["type"] == "commit" and main["sha"] == revision, "public main moved before the release check")
    commit = json.loads(output("gh", "api", f"{repo_url}/commits/{revision}"))
    require(commit["sha"] == revision and commit["commit"]["verification"]["verified"] is True,
            "public main commit is not GitHub-verified")


def require_release_environments(platforms=PAIRED):
    require(platforms in RELEASE_ASSETS, "unknown release platforms")
    base = f"repos/{PUBLIC_REPO}/environments"
    names = ("android-release-signing", "release-publish")
    if platforms == PAIRED:
        names = ("macos-release", *names)
    for name in names:
        env = json.loads(output("gh", "api", f"{base}/{name}"))
        require(env.get("name") == name and any(
            rule["type"] == "required_reviewers" and rule.get("reviewers") for rule in env["protection_rules"]),
            f"Configure required reviewers for {name}")
        policy = env.get("deployment_branch_policy") or {}
        require(policy.get("custom_branch_policies") is True, f"Restrict {name} to the main branch")
        branches = json.loads(output("gh", "api", f"{base}/{name}/deployment-branch-policies"))
        require(branches.get("total_count") == 1 and len(branches["branch_policies"]) == 1
                and branches["branch_policies"][0]["name"] == "main"
                and branches["branch_policies"][0].get("type", "branch") == "branch",
                f"Restrict {name} to the main branch")


def daily_approval(revision, value):
    if not value:
        return None
    approval = json.loads(value)
    fields = {"revision", "source_sha256", "release_notes"}
    require(isinstance(approval, dict) and fields <= approval.keys() <= fields | {"platforms"}
            and all(isinstance(value, str) for value in approval.values())
            and re.fullmatch(r"[a-f0-9]{40}", approval["revision"])
            and re.fullmatch(r"[a-f0-9]{64}", approval["source_sha256"]),
            "daily candidate must name an exact reviewed revision, source digest, and notes")
    approval.setdefault("platforms", PAIRED)
    require(approval["platforms"] in RELEASE_ASSETS, "unknown reviewed release platforms")
    return approval if approval["revision"] == revision else None


def tracked_release_version():
    values = {}
    path = Path("out/app/android/release-version.properties")
    for line in path.read_text().splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        key, separator, value = line.partition("=")
        require(separator and key not in values, "invalid signed Android release version metadata")
        values[key] = value
    require(values.keys() == {"versionName", "versionCode"} and re.fullmatch(r"[1-9][0-9]{0,9}", values["versionCode"]),
            "invalid signed Android release version metadata")
    return values["versionName"], int(values["versionCode"])


def source_already_public(releases, digest):
    for release in releases:
        if release["draft"] or release["prerelease"]:
            continue
        assets = {asset["name"]: asset for asset in release["assets"]}
        source = assets.get("mux-source.zip")
        if source and source.get("state") == "uploaded" and source.get("digest") == "sha256:" + digest:
            require(len(assets) == len(release["assets"])
                    and assets.get("release-manifest.json", {}).get("state") == "uploaded",
                    "existing public source release has incomplete metadata")
            return True
    return False


def write_ci_outputs(**fields):
    with Path(os.environ["GITHUB_OUTPUT"]).open("a") as stream:
        for name, value in fields.items():
            print(f"{name}={value}", file=stream)


def release_skip(reason):
    print(reason)
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a") as summary:
        print("### Daily GitHub release", "", reason, sep="\n", file=summary)
    write_ci_outputs(build="false")


def plan_ci(args):
    event = os.environ["GITHUB_EVENT_NAME"]
    revision = os.environ["GITHUB_SHA"]
    require(re.fullmatch(r"[a-f0-9]{40}", revision), "workflow revision is invalid")
    require(event in ("schedule", "workflow_dispatch"), "release event is unsupported")
    daily = event == "schedule"
    publication = os.environ.get("PUBLICATION_ENABLED") == "true"
    if daily:
        if not publication or os.environ.get("DAILY_ENABLED") != "true":
            return release_skip("Daily GitHub publication is disabled.")
        approval = daily_approval(revision, os.environ.get("DAILY_APPROVAL", ""))
        if approval is None:
            return release_skip("No reviewed candidate matches the public main tip.")
        version, version_code = tracked_release_version()
        review = approval["source_sha256"]
        notes = approval["release_notes"]
        platforms = approval["platforms"]
        publish, play = True, False
    else:
        require(os.environ["SELECTED_REVISION"] == revision, "dispatch is not pinned to its main tip")
        version = os.environ["SELECTED_VERSION"]
        code = os.environ["SELECTED_VERSION_CODE"]
        require(re.fullmatch(r"[1-9][0-9]{0,9}", code), "invalid Android version code")
        version_code = int(code)
        review = os.environ.get("REVIEWED_DIGEST", "")
        notes = os.environ.get("MUX_RELEASE_NOTES", "")
        publish = os.environ.get("PUBLISH") == "true"
        play = os.environ.get("PUBLISH_PLAY") == "true"
        require(not play or publish, "Play publication requires explicit Publish and Publish to Play Internal")
        platforms = PAIRED
    require(not publish or (publication and re.fullmatch(r"[a-f0-9]{64}", review)),
            "publication requires repository opt-in and a reviewed source digest")
    candidate = argparse.Namespace(revision=revision, version=version, version_code=version_code, directory=args.directory,
                                   reviewed_source_sha256=review, release_notes=notes)
    validate(candidate)
    signed_public_main(revision)
    digest = prepare(candidate)
    if publish:
        releases = github_releases()
        if daily and source_already_public(releases, digest):
            return release_skip("The exact reviewed source is already public. No build is needed.")
        tag = f"v{version}"
        prior = github_check(candidate, tag, releases)
        source = verified_source_commit(candidate)
        check_release_tag(tag, source, required=bool(prior and not prior["draft"]))
        require(not daily or not prior or prior["draft"], "the selected release version is already public")
        require_release_environments(platforms)
    write_ci_outputs(build="true", revision=revision, version=version, code=version_code, digest=digest,
                     sign=str(publish).lower(), play=str(play).lower(), daily=str(daily).lower(), platforms=platforms)
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a") as summary:
        print("### Release inputs", "", f"Corresponding Source SHA-256: {digest}",
              "Platforms: Android" if platforms == ANDROID_ONLY else "Platforms: Android and macOS",
              sep="\n", file=summary)


def check_ci_publication(args):
    event = os.environ["GITHUB_EVENT_NAME"]
    require(event in ("schedule", "workflow_dispatch"), "release event is unsupported")
    if args.command == "publish":
        require(event == "workflow_dispatch" and os.environ.get("PUBLISH_PLAY") == "true",
                "Play requires explicit manual dispatch")
    require(os.environ.get("PUBLICATION_ENABLED") == "true", "publication is disabled")
    platforms = getattr(args, "platforms", PAIRED)
    require(event == "schedule" or platforms == PAIRED, "the Android-only lane requires a reviewed scheduled candidate")
    revision = os.environ["GITHUB_SHA"]
    require(re.fullmatch(r"[a-f0-9]{40}", revision) and output("git", "rev-parse", "HEAD") == revision,
            "publication checkout is not the selected revision")
    require(re.fullmatch(r"[a-f0-9]{64}", args.reviewed_source_sha256)
            and sha256(args.directory / "mux-source.zip") == args.reviewed_source_sha256, "reviewed source digest changed")
    if event == "schedule":
        approval = daily_approval(revision, os.environ.get("DAILY_APPROVAL", ""))
        require(os.environ.get("DAILY_ENABLED") == "true" and approval
                and approval["source_sha256"] == args.reviewed_source_sha256
                and approval["platforms"] == platforms
                and approval["release_notes"].strip() == notes_path(args.directory)
                and tracked_release_version() == (args.version, args.version_code),
                "daily candidate approval changed before publication")
    signed_public_main(revision)
    require_release_environments(platforms)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    command_handlers = {"prepare": lambda args: print(prepare(args)), "assemble": assemble,
                        "publish": publish, "publish-github": publish_github_only}
    for name in command_handlers:
        command = commands.add_parser(name)
        command.add_argument("--version", required=True)
        command.add_argument("--version-code", type=int, required=True)
        command.add_argument("--directory", type=Path, required=True)
    commands.choices["prepare"].add_argument("--revision", required=True)
    commands.choices["prepare"].add_argument("--reviewed-source-sha256", default="")
    for name in ("publish", "publish-github"):
        commands.choices[name].add_argument("--reviewed-source-sha256", required=True)
    for name in ("assemble", "publish-github"):
        commands.choices[name].add_argument("--platforms", choices=RELEASE_ASSETS, default=PAIRED)
    ci_plan = commands.add_parser("ci-plan")
    ci_plan.add_argument("--directory", type=Path, required=True)
    local_run = commands.add_parser("local-run", help="Retire completed local scratch around a release operator")
    focus_run = commands.add_parser("focus-run", help="Qualify exact source in a managed focus worktree")
    for local in (local_run, focus_run):
        local.add_argument("--primary", type=Path, required=True)
        local.add_argument("--slots", type=Path, required=True)
        local.add_argument("--next-free-bytes", type=int, required=True)
    local_run.add_argument("--preview", action="store_true")
    focus_run.add_argument("--ref", required=True)
    focus_run.add_argument("--run-id", required=True)
    focus_run.add_argument("--evidence", type=Path, action="append", default=[])
    focus_run.add_argument("--disposable", type=Path, action="append", default=[])
    focus_run.add_argument("--hold-for", help="Name the active retry or investigation keeping the checkout")
    for local in (local_run, focus_run):
        local.add_argument("operator", nargs=argparse.REMAINDER)
    local_storage = commands.add_parser("local-storage", help="Report local release storage without applying cleanup")
    local_storage.add_argument("--primary", type=Path, required=True)
    close_failure = commands.add_parser("local-close-failure", help="Record an owner-closed failed package")
    close_failure.add_argument("--primary", type=Path, required=True)
    close_failure.add_argument("--slots", type=Path, required=True)
    close_failure.add_argument("--run-id", required=True)
    close_failure.add_argument("--exit-status", type=int, required=True)
    close_failure.add_argument("--evidence", type=Path, action="append", required=True)
    close_failure.add_argument("--disposable", type=Path, action="append", required=True)
    args = parser.parse_args()
    try:
        local_handlers = {"local-run": "run", "focus-run": "focus_run", "local-storage": "storage_report",
                          "local-close-failure": "close_failure"}
        if args.command in local_handlers:
            run_local = runpy.run_path(str(Path(__file__).with_name("release-local.py")))[local_handlers[args.command]]
            parser.exit(run_local(args))
        elif args.command == "ci-plan":
            plan_ci(args)
        else:
            validate(args)
            if args.command in ("publish", "publish-github"):
                check_ci_publication(args)
            command_handlers[args.command](args)
    except (KeyError, OSError, ValueError, subprocess.SubprocessError,
            tarfile.TarError, zipfile.BadZipFile) as error:
        # Avoid serializing credential objects, request URLs or remote response contents.
        parser.exit(1, f"Release stopped: {error}\n" if type(error) is ValueError else
                    f"Release stopped: {type(error).__name__}\n")


if __name__ == "__main__":
    main()
