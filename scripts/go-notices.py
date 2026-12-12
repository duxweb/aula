#!/usr/bin/env python3
"""Write an offline dependency manifest and notices for one built Go executable."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import zipfile

EVIDENCE = Path(__file__).resolve().with_name("go-notices-evidence")


def go(*args):
    env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off",
               GOSUMDB="off", GOFLAGS="", GOTELEMETRY="off")
    return subprocess.check_output(["go", *args], env=env, stderr=subprocess.DEVNULL)


def sha256(stream):
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
    return digest.hexdigest()


def escape(value):
    return re.sub(r"[A-Z]", lambda match: "!" + match[0].lower(), value)


def valid_module(name):
    return all(re.fullmatch(r"[A-Za-z0-9_~+-][A-Za-z0-9._~+-]*", part)
               for part in name.split("/"))


def notice_kind(name):
    # Restrict snapshots to conventional module-level documents.
    parts = name.split("/")
    if len(parts) == 2 and parts[0].lower() in ("licenses", "notices"):
        if re.fullmatch(r"[\w.+-]+\.(?:txt|md|rst)", parts[1], re.I):
            return parts[0].lower()[:-1]
    if len(parts) != 1 or name.lower().endswith((".go", ".py", ".js", ".json")):
        return None
    if re.fullmatch(r"(?:licen[cs]e|copying|unlicense)(?:[._ -][\w. +()-]+)?", name, re.I):
        return "license"
    if re.fullmatch(r"(?:(?:open source )?notices?|copyright|patents)(?:[._ -][\w. +()-]+)?", name, re.I):
        return "notice"
    return None


def archive_documents(path, prefix, declaration=None):
    # Match golang.org/x/mod/sumdb/dirhash.HashZip with Hash1.
    digest = hashlib.sha256()
    documents = {}
    declaration_sum = None
    with zipfile.ZipFile(path) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)):
            raise ValueError("duplicate archive entry")
        for name in sorted(names):
            if not name.startswith(prefix) or "\n" in name:
                raise ValueError("invalid archive entry")
            with archive.open(name) as stream:
                checksum = sha256(stream)
            digest.update(f"{checksum}  {name}\n".encode())
            relative = name[len(prefix):]
            if relative == declaration:
                declaration_sum = checksum
            if notice_kind(relative):
                documents[relative] = archive.read(name)
    return "h1:" + base64.b64encode(digest.digest()).decode(), documents, declaration_sum


def evidence_index():
    items = json.loads((EVIDENCE / "index.json").read_bytes())
    index = {(item["module"], item["version"], item["sum"]): item for item in items}
    if len(index) != len(items):
        raise ValueError("duplicate evidence")
    return index


def supplement(record, documents, evidence, declaration_sum):
    # An exact module match and a verified declaration are prerequisites.
    if declaration_sum is None or declaration_sum != evidence["declaration_sha256"]:
        record["issues"].append("upstream reference differs from the archived file")
        return
    if "file" not in evidence:
        record["upstream"] = evidence
        record["issues"].append("upstream licensing unresolved")
        return
    name = evidence["file"]
    if not re.fullmatch(r"LICENSE-[A-Za-z0-9-]+", name) or name in documents:
        record["issues"].append("invalid supplemental document name")
        return
    try:
        data = (EVIDENCE / name).read_bytes()
    except OSError:
        record["issues"].append("missing supplemental license")
        return
    if not data.strip() or b"\x00" in data or hashlib.sha256(data).hexdigest() != evidence["sha256"]:
        record["issues"].append("invalid supplemental license or checksum mismatch")
        return
    if "empty_document" in evidence:
        original = evidence["empty_document"]
        if documents.get(original) != b"" or evidence["empty_document_sha256"] != hashlib.sha256(b"").hexdigest():
            record["issues"].append("unexpected original license contents")
            return
        # Preserve the empty file's identity in upstream and label the actual
        # license separately. Any unrelated missing document still fails.
        del documents[original]
    documents[name] = data
    record["upstream"] = evidence


def collect(module, cache, index):
    name = module.get("Path", "")
    if not valid_module(name):
        return {"module": "[invalid]", "issues": ["invalid module name"]}, {}
    record = {"module": name, "issues": []}
    effective = module.get("Replace") or module
    version = effective.get("Version", "")
    target = effective.get("Path", "")
    if effective is not module:
        requested = module.get("Version", "")
        if re.fullmatch(r"v[\w.+-]+", requested):
            record["requested_version"] = requested
    if not re.fullmatch(r"v[\w.+-]+", version) or not valid_module(target):
        record["issues"].append("local replacement or unversioned module")
        return record, {}
    if effective is not module:
        record["replacement"] = target
    record["version"] = version
    checksum = effective.get("Sum", "")
    if not re.fullmatch(r"h1:[A-Za-z0-9+/]{43}=", checksum):
        record["issues"].append("missing embedded h1 checksum")
        return record, {}
    record["sum"] = checksum
    evidence = index.get((target, version, checksum))
    path = cache / "cache/download" / escape(target) / "@v" / (escape(version) + ".zip")
    try:
        actual, documents, declaration_sum = archive_documents(
            path, f"{target}@{version}/", evidence["declaration"] if evidence else None)
    except (OSError, ValueError, zipfile.BadZipFile, RuntimeError):
        record["issues"].append("missing or invalid cached module archive")
        return record, {}
    if actual != checksum:
        record["issues"].append("module checksum mismatch")
        return record, {}
    record["verified"] = True
    if evidence:
        supplement(record, documents, evidence, declaration_sum)
    return record, documents


def generate(binary, output):
    index = evidence_index()
    info = json.loads(go("version", "-m", "-json", str(binary.resolve())))
    environment = json.loads(go("env", "-json", "GOMODCACHE", "GOROOT", "GOVERSION"))
    version = info["GoVersion"]
    if not re.fullmatch(r"go[0-9][\w.]*", version):
        raise ValueError("unknown Go version")
    with binary.open("rb") as stream:
        manifest = {"binary_sha256": sha256(stream), "modules": []}
    runtime = {"module": "Go runtime", "version": version, "issues": []}
    manifest["runtime"] = runtime
    documents = {}
    if environment["GOVERSION"] == version:
        for name in ("LICENSE", "PATENTS", "NOTICE"):
            path = Path(environment["GOROOT"]) / name
            if path.is_file():
                documents[name] = path.read_bytes()
    else:
        runtime["issues"].append("Go toolchain version differs from build")
    output.mkdir(parents=True, exist_ok=False)
    with (output / "THIRD_PARTY_NOTICES.txt").open("wb") as notices:
        snapshot(runtime, documents, notices)
        for module in sorted(info.get("Deps", []), key=lambda item: item["Path"]):
            record, documents = collect(module, Path(environment["GOMODCACHE"]), index)
            manifest["modules"].append(record)
            snapshot(record, documents, notices)
    missing = 0
    for record in [runtime, *manifest["modules"]]:
        if record["issues"]:
            missing += 1
            print(record["module"] + ": " + ", ".join(record["issues"]), file=sys.stderr)
    (output / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print(f"{len(manifest['modules'])} dependencies, entries needing review: {missing}")
    return missing


def snapshot(record, documents, notices):
    label = record.get("replacement", record["module"]) + " " + record.get("version", "")
    notices.write(f"\n===== {label.strip()} =====\n".encode())
    if "upstream" in record:
        evidence = record["upstream"]
        notices.write((evidence["basis"] + "\nReference: " + evidence["reference"] + "\n").encode())
        if "source" in evidence:
            notices.write(("Supplemental license: " + evidence["source"] + "\n").encode())
    record["documents"] = []
    for name, data in sorted(documents.items()):
        if not data.strip() or b"\x00" in data:
            record["issues"].append(f"empty or binary document: {name}")
            continue
        notices.write(f"\n--- {name} ---\n".encode())
        notices.write(data + b"\n")
        record["documents"].append({"name": name, "sha256": hashlib.sha256(data).hexdigest()})
    if not record["issues"] and not any(notice_kind(doc["name"]) == "license"
                                        for doc in record["documents"]):
        record["issues"].append("no module-level license found")
    if record["issues"]:
        notices.write(("Review required: " + ", ".join(record["issues"]) + "\n").encode())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("output", type=Path, help="New output directory")
    parser.add_argument("--strict", action="store_true", help="Exit 1 for unresolved entries")
    args = parser.parse_args()
    if not args.binary.is_file() or args.output.exists():
        parser.error("Provide an existing binary and a new output directory.")
    try:
        missing = generate(args.binary, args.output)
    except (OSError, subprocess.CalledProcessError, ValueError, KeyError, TypeError):
        parser.error("Cannot read Go build metadata, access the cache, or write the report.")
    return 1 if missing and args.strict else 0


if __name__ == "__main__":
    sys.exit(main())
