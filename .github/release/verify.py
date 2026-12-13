"""Create and verify the GNSS release manifest using the actual build outputs."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import zipfile

APK = "GNSS-Tracker-debug.apk"
COMMAND = {
    "GNSS-Command-macos-arm64": ("darwin", "arm64"),
    "GNSS-Command-windows-x64.exe": ("windows", "amd64"),
    "GNSS-Command-linux-x64": ("linux", "amd64"),
}
PRODUCTS = (APK, *COMMAND)
RELEASE_FILES = {*PRODUCTS, "manifest.json", "SHA256SUMS"}
APP_ID = "org.gnss.tracking"
FIELD_SIGNER = "1a826d85e431a7370fbe48abd6f9ff460c955b549cf6b6e4e4a492f0a4a6353e"
VERSION = re.compile(r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)")
REVISION = re.compile(r"[0-9a-f]{40}")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def run(*args):
    return subprocess.check_output(args, text=True)


def file_info(path):
    with path.open("rb") as source:
        return {"sha256": hashlib.file_digest(source, "sha256").hexdigest(),
                "bytes": path.stat().st_size}


def android_metadata(path, revision, build_tools, field, legacy):
    output = run(build_tools / "aapt", "dump", "badging", path)
    package = next(line for line in output.splitlines() if line.startswith("package: "))
    fields = dict(re.findall(r"(\w+)='([^']*)'", package))
    require(fields["name"] == APP_ID and "application-debuggable" in output,
            "Unexpected Android application ID or build type")
    certs = run(build_tools / "apksigner", "verify", "--print-certs", path)
    signers = re.findall(r"^Signer #\d+ certificate SHA-256 digest: (\w+)$", certs, re.M)
    require(len(signers) == 1, "Expected exactly one APK signing certificate")
    require(not field or signers == [FIELD_SIGNER], "Unexpected APK signing certificate")
    run(build_tools / "zipalign", "-c", "-P", "16", "4", path)
    with zipfile.ZipFile(path) as apk:
        libraries = {n for n in apk.namelist() if n.endswith("/libgnss_pairing.so")}
        expected = {f"lib/{abi}/libgnss_pairing.so" for abi in
                    ("armeabi-v7a", "arm64-v8a", "x86", "x86_64")}
        require(libraries == (set() if legacy else expected), "Unexpected Android pairing ABIs")
        require(all(apk.getinfo(n).compress_type == zipfile.ZIP_STORED for n in libraries),
                "Android pairing libraries must be uncompressed")
        require(any(revision.encode() in apk.read(n) for n in apk.namelist() if n.endswith(".dex")),
                "APK does not contain the expected source revision")
    return {
        "application_id": APP_ID, "android_version": fields["versionName"],
        "android_version_code": int(fields["versionCode"]), "android_signer_sha256": signers[0],
        "android_min_sdk": int(re.search(r"^sdkVersion:'(\d+)'$", output, re.M)[1]),
        "android_target_sdk": int(re.search(r"^targetSdkVersion:'(\d+)'$", output, re.M)[1]),
    }


def inspect(root, revision, build_tools, field, legacy):
    require(REVISION.fullmatch(revision), "Invalid source revision")
    metadata = android_metadata(root / APK, revision, build_tools, field, legacy)
    for name, (goos, goarch) in COMMAND.items():
        settings = dict(line.removeprefix("\tbuild\t").split("=", 1) for line in
                        run("go", "version", "-m", root / name).splitlines()
                        if line.startswith("\tbuild\t") and "=" in line)
        expected = {"GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "0",
                    "vcs.revision": revision, "vcs.modified": "false"}
        require(all(settings.get(key) == value
                    for key, value in expected.items()), f"Unexpected build provenance for {name}")
    metadata["assets"] = {name: file_info(root / name) for name in PRODUCTS}
    metadata["source_revision"] = revision
    return metadata


def checksums(metadata, root, legacy):
    hashes = {name: asset["sha256"] for name, asset in metadata["assets"].items()}
    if not legacy:
        hashes["manifest.json"] = file_info(root / "manifest.json")["sha256"]
    return "".join(f"{digest}  {name}\n" for name, digest in hashes.items())


def check_version(metadata, version, code, previous_code):
    require(VERSION.fullmatch(version) and metadata["android_version"] == version,
            "APK versionName differs from the intended version")
    require(metadata["android_version_code"] == code and code > previous_code,
            "APK versionCode differs from the candidate or is not increasing")


def verify_manifest(manifest, metadata, sums, expected_sums, legacy):
    fields = ("source_revision", "android_version", "assets", "android_min_sdk", "android_target_sdk")
    for field in fields if legacy else metadata:
        require(manifest.get(field) == metadata[field], f"Manifest mismatch: {field}")
    require(sums == expected_sums, "SHA256SUMS differs from the verified files")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", choices=("create", "verify"))
    parser.add_argument("directory", type=Path)
    parser.add_argument("--revision", required=True)
    parser.add_argument("--version")
    parser.add_argument("--code", type=int)
    parser.add_argument("--previous-code", type=int, default=0)
    parser.add_argument("--field", action="store_true")
    parser.add_argument("--legacy", action="store_true")
    args = parser.parse_args()
    tools = Path(os.environ["ANDROID_HOME"]) / "build-tools/35.0.0"
    root = args.directory
    if args.operation == "verify":
        require({p.name for p in root.iterdir()} == RELEASE_FILES, "Unexpected release asset set")
    data = inspect(root, args.revision, tools, args.field, args.legacy)
    if args.version is not None:
        check_version(data, args.version, args.code, args.previous_code)
    manifest = root / "manifest.json"
    sums = root / "SHA256SUMS"
    if args.operation == "create":
        data["command_protocol"] = 1
        data["build"] = {
            "go": run("go", "version").strip(),
            "workflow_run": f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}"
                            f"/actions/runs/{os.environ['GITHUB_RUN_ID']}",
            "attempt": int(os.environ["GITHUB_RUN_ATTEMPT"]),
            "event": os.environ["GITHUB_EVENT_NAME"], "ref": os.environ["GITHUB_REF"],
        }
        manifest.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
        sums.write_text(checksums(data, root, False), encoding="utf-8")
    else:
        verify_manifest(json.loads(manifest.read_text(encoding="utf-8")), data,
                        sums.read_text(encoding="utf-8"), checksums(data, root, args.legacy), args.legacy)
    print(json.dumps(data, indent=2))


if __name__ == "__main__":
    main()
