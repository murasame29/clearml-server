#!/usr/bin/env python3
"""Generate docs/compat/endpoints.json and docs/compat/endpoint-matrix.md.

Parses apiserver/schema/services/*.conf (HOCON subset, stdlib only), the
@endpoint decorators in apiserver/services/**/*.py (via ast) and Go sources
under internal/ to report implementation status. Output is deterministic.

Usage: python3 hack/api_inventory.py [--check]
  --check  exit 1 if the generated files differ from the committed ones.
"""
import argparse
import ast
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCHEMA_DIR = ROOT / "apiserver" / "schema" / "services"
SERVICES_DIR = ROOT / "apiserver" / "services"
GO_DIR = ROOT / "internal"
OUT_DIR = ROOT / "docs" / "compat"
VERSION_RE = re.compile(r"^\d+\.\d+$")
NAME_RE = re.compile(r'"([a-z_0-9]+\.[a-z_0-9]+)"')


class HoconError(ValueError):
    pass


class Parser:
    """Minimal HOCON reader: objects, lists, quoted/unquoted scalars, comments."""

    def __init__(self, text, source):
        self.s = text
        self.i = 0
        self.source = source

    def error(self, msg):
        line = self.s.count("\n", 0, self.i) + 1
        raise HoconError(f"{self.source}:{line}: {msg}")

    def skip(self, newlines=True):
        s = self.s
        while self.i < len(s):
            c = s[self.i]
            if c in " \t\r" or (newlines and c in "\n,"):
                self.i += 1
            elif c == "#" or s.startswith("//", self.i):
                while self.i < len(s) and s[self.i] != "\n":
                    self.i += 1
            else:
                break

    def quoted(self):
        s = self.s
        if s.startswith('"""', self.i):
            end = s.find('"""', self.i + 3)
            if end < 0:
                self.error("unterminated triple-quoted string")
            val = s[self.i + 3 : end]
            self.i = end + 3
            while s.startswith('"', self.i):  # trailing quotes belong to the string
                val += '"'
                self.i += 1
            return val
        j = self.i + 1
        out = []
        while j < len(s) and s[j] != '"':
            if s[j] == "\\" and j + 1 < len(s):
                out.append(s[j : j + 2])
                j += 2
            else:
                out.append(s[j])
                j += 1
        if j >= len(s):
            self.error("unterminated string")
        self.i = j + 1
        return "".join(out)

    def unquoted(self, stops):
        s = self.s
        j = self.i
        while j < len(s) and s[j] not in stops and s[j] != "\n":
            if s[j] == "#" or s.startswith("//", j):
                break
            j += 1
        val = s[self.i : j].strip()
        self.i = j
        return val

    def key(self):
        if self.s[self.i] == '"':
            return self.quoted()
        k = self.unquoted(":={ \t")
        if not k:
            self.error("empty key")
        return k

    def subst(self):
        end = self.s.find("}", self.i)
        ref = self.s[self.i + 2 : end].lstrip("?")
        self.i = end + 1
        return ref

    def value(self):
        self.skip(newlines=False)
        c = self.s[self.i] if self.i < len(self.s) else ""
        if c == "[":
            return self.array()
        if c == '"':
            val = self.quoted()
            self.skip(newlines=False)
            return val
        if c not in "{$":
            return self.unquoted(",]}")
        merged = {}
        while True:
            self.skip(newlines=False)
            c = self.s[self.i] if self.i < len(self.s) else ""
            if self.s.startswith("${", self.i):
                merged.setdefault("$subst", []).append(self.subst())
            elif c == "{":
                self.i += 1
                body = self.obj("}")
                for k, v in body.items():
                    merged[k] = v
            else:
                return merged

    def array(self):
        self.i += 1
        items = []
        while True:
            self.skip()
            if self.i >= len(self.s):
                self.error("unterminated array")
            if self.s[self.i] == "]":
                self.i += 1
                return items
            items.append(self.value())

    def obj(self, end):
        result = {}
        while True:
            self.skip()
            if self.i >= len(self.s):
                if end:
                    self.error("unterminated object")
                return result
            if end and self.s[self.i] == end:
                self.i += 1
                return result
            if self.s.startswith("include", self.i) and self.s[self.i + 7 : self.i + 8] in " \t":
                self.i += 7
                self.skip(newlines=False)
                self.value()  # includes only add shared definitions
                continue
            key = self.key()
            self.skip(newlines=False)
            if self.i < len(self.s) and self.s[self.i] in ":=":
                self.i += 1
            val = self.value()
            if isinstance(val, dict) and isinstance(result.get(key), dict):
                result[key].update(val)
            else:
                result[key] = val


def parse_hocon(path):
    return Parser(path.read_text(encoding="utf-8"), str(path.relative_to(ROOT))).obj(None)


def as_bool(value):
    return str(value).strip().lower() == "true"


def as_list(value):
    if isinstance(value, list):
        return [str(v) for v in value]
    return [str(value)]


def resolve_subst(conf, body, depth=0):
    refs = body.get("$subst") if isinstance(body, dict) else None
    if not refs or depth > 10:
        return body
    merged = {}
    for ref in refs:
        node = conf
        for seg in re.findall(r'"([^"]+)"|([^.]+)', ref):
            node = node.get(seg[0] or seg[1], {}) if isinstance(node, dict) else {}
        merged.update(resolve_subst(conf, node, depth + 1))
    merged.update({k: v for k, v in body.items() if k != "$subst"})
    return merged


def schema_ref(section):
    if not isinstance(section, dict):
        return None
    ref = section.get("$ref")
    if ref:
        return ref.rsplit("/", 1)[-1]
    return "inline"


def load_schema():
    defaults = parse_hocon(SCHEMA_DIR / "_api_defaults.conf")
    services = {}
    for path in sorted(SCHEMA_DIR.glob("*.conf")):
        if path.name.startswith("_"):
            continue
        conf = parse_hocon(path)
        sdefaults = {**defaults, **conf.get("_default", {})}
        for name, group in conf.items():
            if name.startswith("_") or not isinstance(group, dict):
                continue
            versions = []
            for ver, body in group.items():
                if not VERSION_RE.match(ver):
                    continue
                body = resolve_subst(conf, body)
                req = body.get("request", body.get("batch_request"))
                versions.append(
                    {
                        "version": ver,
                        "request_schema": schema_ref(req),
                        "response_schema": schema_ref(body.get("response")),
                        "batch": "batch_request" in body and "request" not in body,
                    }
                )
            versions.sort(key=lambda v: tuple(int(p) for p in v["version"].split(".")))
            full = f"{path.stem}.{name}"
            services[full] = {
                "name": full,
                "service": path.stem,
                "action": name,
                "authorize": as_bool(group.get("authorize", sdefaults["authorize"])),
                "internal": as_bool(group.get("internal", sdefaults["internal"])),
                "allow_roles": as_list(group.get("allow_roles", sdefaults["allow_roles"])),
                "versions": versions,
                "schema_file": str(path.relative_to(ROOT)),
            }
    return services


def model_name(node):
    if node is None:
        return None
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute):
        return node.attr
    return ast.unparse(node)


def load_python_endpoints():
    found = {}
    for path in sorted(SERVICES_DIR.rglob("*.py")):
        tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
        for node in ast.walk(tree):
            if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
                continue
            for dec in node.decorator_list:
                if not (
                    isinstance(dec, ast.Call)
                    and isinstance(dec.func, ast.Name)
                    and dec.func.id == "endpoint"
                    and dec.args
                    and isinstance(dec.args[0], ast.Constant)
                ):
                    continue
                kw = {k.arg: k.value for k in dec.keywords}
                min_version = kw.get("min_version")
                entry = found.setdefault(dec.args[0].value, {"impls": []})
                entry["impls"].append(
                    {
                        "min_version": min_version.value if isinstance(min_version, ast.Constant) else "1.0",
                        "request_model": model_name(kw.get("request_data_model")),
                        "response_model": model_name(kw.get("response_data_model")),
                        "source": f"{path.relative_to(ROOT)}",
                        "function": node.name,
                    }
                )
    return found


def load_go_implementations(names):
    impl = {}
    if not GO_DIR.is_dir():
        return impl
    for path in sorted(GO_DIR.rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        for match in NAME_RE.finditer(text):
            if match.group(1) in names:
                impl.setdefault(match.group(1), set()).add(str(path.relative_to(ROOT)))
    return {k: sorted(v) for k, v in impl.items()}


def join_unique(values):
    return sorted({v for v in values if v})


def build():
    schema = load_schema()
    py = load_python_endpoints()
    go = load_go_implementations(set(schema))
    endpoints = []
    for name in sorted(schema):
        ep = dict(schema[name])
        impls = py.get(name, {}).get("impls", [])
        ep["request_models"] = join_unique(i["request_model"] for i in impls)
        ep["response_models"] = join_unique(i["response_model"] for i in impls)
        ep["python_sources"] = join_unique(i["source"] for i in impls)
        ep["python_implemented"] = bool(impls)
        ep["go_sources"] = go.get(name, [])
        ep["go_status"] = "implemented" if name in go else "missing"
        endpoints.append(ep)
    orphan_py = sorted(set(py) - set(schema))
    return {
        "summary": {
            "endpoints": len(endpoints),
            "versions": sum(len(e["versions"]) for e in endpoints),
            "go_implemented": sum(e["go_status"] == "implemented" for e in endpoints),
            "go_missing": sum(e["go_status"] == "missing" for e in endpoints),
            "python_decorated_without_schema": orphan_py,
        },
        "endpoints": endpoints,
    }


def cell(values, empty="-"):
    return ", ".join(f"`{v}`" for v in values) if values else empty


def render_markdown(data):
    s = data["summary"]
    lines = [
        "# Endpoint compatibility matrix",
        "",
        "<!-- Generated by hack/api_inventory.py. Do not edit by hand. -->",
        "",
        f"Endpoints: {s['endpoints']}. Registered versions: {s['versions']}. "
        f"Go implemented: {s['go_implemented']}. Go missing: {s['go_missing']}.",
        "",
        "Request/response models are the Python API model names from the `@endpoint` "
        "decorator; `-` means the endpoint declares none (schema-only or untyped). "
        "Go status is `implemented` when a non-test Go file under `internal/` "
        "contains the endpoint name as a string literal.",
        "",
        "| Endpoint | Versions | Authorize | Roles | Internal | Request model | Response model | Source | Go status |",
        "|---|---|---|---|---|---|---|---|---|",
    ]
    for e in data["endpoints"]:
        source = join_unique([e["schema_file"]] + e["python_sources"])
        go_cell = "implemented (" + ", ".join(f"`{p}`" for p in e["go_sources"]) + ")" if e["go_sources"] else "missing"
        lines.append(
            "| `{}` | {} | {} | {} | {} | {} | {} | {} | {} |".format(
                e["name"],
                ", ".join(v["version"] for v in e["versions"]),
                str(e["authorize"]).lower(),
                cell(e["allow_roles"]),
                str(e["internal"]).lower(),
                cell(e["request_models"]),
                cell(e["response_models"]),
                cell(source),
                go_cell,
            )
        )
    if s["python_decorated_without_schema"]:
        lines += ["", "## Python endpoints without a schema entry", ""]
        lines += [f"- `{n}`" for n in s["python_decorated_without_schema"]]
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--check", action="store_true", help="fail if outputs are stale")
    args = parser.parse_args()
    data = build()
    outputs = {
        OUT_DIR / "endpoints.json": json.dumps(data, indent=2, sort_keys=True) + "\n",
        OUT_DIR / "endpoint-matrix.md": render_markdown(data),
    }
    if args.check:
        stale = [str(p.relative_to(ROOT)) for p, text in outputs.items() if not p.exists() or p.read_text(encoding="utf-8") != text]
        if stale:
            print("stale inventory files: " + ", ".join(stale), file=sys.stderr)
            return 1
        return 0
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    for path, text in outputs.items():
        path.write_text(text, encoding="utf-8")
        print(f"wrote {path.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
