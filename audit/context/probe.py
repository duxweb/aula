"""Score the eight preregistered behavioral checks on a blinded artifact."""
import argparse
import json
import pathlib
import subprocess
import tempfile


def descendants(page, root):
    elements = page.get("elements", {})
    seen = set()
    pending = [root]
    while pending:
        key = pending.pop()
        if not isinstance(key, str) or key in seen or key not in elements:
            continue
        seen.add(key)
        element = elements[key]
        if isinstance(element, dict):
            yield element
            pending.extend(element.get("children", []))
            for children in element.get("slots", {}).values():
                if isinstance(children, list):
                    pending.extend(children)


def score(artifact, catalog):
    page, action = artifact.get("page", {}), artifact.get("action", {})
    with tempfile.TemporaryDirectory() as directory:
        spec = pathlib.Path(directory) / "notes-edit.json"
        spec.write_text(json.dumps(page))
        result = subprocess.run(["node", catalog, str(spec), "--kind", "spec", "--json"],
                                capture_output=True, text=True, timeout=45)
        diagnostics = json.loads(result.stdout)
    params = action.get("params", {})
    root = page.get("root")
    form = page.get("elements", {}).get(root, {})
    props = form.get("props", {})
    fields = {e.get("props", {}).get("name"): e for e in descendants(page, root)
              if e.get("type") == "FormField"}
    value_path = props.get("valuesPath", "")

    def controls(name):
        field = fields.get(name, {})
        return [field] + [e for child in field.get("children", []) for e in descendants(page, child)]

    def bound(element, name):
        return value_path.startswith("/") and element.get("props", {}).get("value") == {
            "$bindState": value_path + "/" + name}

    def multiline(e):
        p = e.get("props", {})
        return (e.get("type") == "Textarea" or p.get("widget") == "Textarea"
                or p.get("fieldType") == "text" and not p.get("widget"))

    checks = [
        result.returncode == 0,
        action.get("action") == "openDrawer" and params.get("src") in
        ("pages/notes-edit.json", "/admin/assets/sample/pages/notes-edit.json"),
        params.get("id") == {"$state": "/$item/id"},
        params.get("mode", "drawer") == "drawer",
        form.get("type") == "FormPage" and props.get("resource") == "notes"
        and props.get("id") == {"$state": "/drawer/id"},
        all(fields.get(n, {}).get("props", {}).get("label") == {"$t": "sample.notes." + n}
            and any(bound(e, n) for e in controls(n)) for n in ("name", "body")),
        any(multiline(e) and bound(e, "body") for e in controls("body")),
        any(e.get("action") == "closeDrawer" for e in as_events(form.get("on", {}).get("saved")))
    ]
    return {"checks": list(map(int, checks)), "catalog": diagnostics}


def as_events(value):
    return [e for e in (value if isinstance(value, list) else [value]) if isinstance(e, dict)]


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("artifacts", type=pathlib.Path)
    parser.add_argument("--catalog", required=True)
    args = parser.parse_args()
    results = {path.stem: score(json.loads(path.read_text()), args.catalog)
               for path in sorted(args.artifacts.glob("*.json"))}
    print(json.dumps(results, indent=2, ensure_ascii=False))
