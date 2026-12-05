"""Check inventory, classified line coverage, conditions, and blind-score arithmetic."""
import argparse
import csv
import hashlib
import json
import pathlib
from statistics import median


root = pathlib.Path(__file__).resolve().parent
parser = argparse.ArgumentParser()
parser.add_argument("--original", type=pathlib.Path, help="checkout of any condition A commit")
args = parser.parse_args()
read = lambda name: json.loads((root / name).read_text())
inventory = read("inventory.json")
rows = []
for path in sorted(root.glob("claims-*.tsv")):
    with path.open() as source:
        rows.extend(csv.DictReader(source, delimiter="\t"))
for path, entry in inventory.items():
    live = root.parent.parent / path
    assert (live.stat().st_size if live.exists() else 0) == entry["current_bytes"], path
    claims = [r for r in rows if r["file"] == path]
    assert claims, path
    for row in claims:
        assert row["class"] in ("D", "E", "J") and row["evidence"] and row["action"], row
    if args.original:
        data = (args.original / path).read_bytes()
        assert len(data) == entry["bytes"] and hashlib.sha256(data).hexdigest() == entry["sha256"], path
        lines = data.decode().splitlines()
        covered = set()
        for r in claims:
            first, last = int(r["start"]), int(r["end"])
            assert 1 <= first <= last <= len(lines), r
            covered.update(range(first, last + 1))
        missing = [n for n, line in enumerate(lines, 1) if n not in covered and line.strip()
                   and not line.strip().startswith(("#", "```")) and set(line.strip()) - set("|- :")]
        assert not missing, (path, missing)
card, objective, judge = read("scorecard.json"), read("objective.json"), read("judge.json")
for trial in card["trials"]:
    key = trial["artifact"]
    assert trial["score"] == sum(objective[key]["checks"]) + judge[key]["labels"] + judge[key]["roundtrip"]
assert len({r["id"] for r in card["trials"]}) == len(card["trials"])
assert len({r["artifact"] for r in card["trials"]}) == len(card["trials"])
selected = "C"
for candidate in ("D", "E", "B", "A"):
    def group_score(condition):
        return median(r["score"] for r in card["trials"] if r["condition"] == condition)
    if group_score(candidate) >= group_score(selected) + 2:
        selected = candidate
assert selected == "E"
assert hashlib.sha256((root.parent.parent / "docs/admin-pages.md").read_bytes()).hexdigest() == read("binding-protocol.json")["sha256"]
for condition in sorted({r["condition"] for r in card["trials"]}):
    scores = [r["score"] for r in card["trials"] if r["condition"] == condition]
    assert len(scores) == 3
    print(condition, scores, median(scores))
print(f"{len(inventory)} original documents, {len(rows)} classified ranges")
