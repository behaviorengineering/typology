#!/usr/bin/env python3
"""Fail closed if assembly-graph JSON drifts from the portable contract."""
import json
import sys

path = sys.argv[1]
with open(path, encoding="utf-8") as f:
    doc = json.load(f)

nodes = doc.get("nodes") or []
edges = doc.get("edges") or []
if not nodes or not edges:
    raise SystemExit("assembly graph empty")

node0 = nodes[0]
for key in ("id", "path", "inDegree", "outDegree", "imports", "importedBy", "isHub", "isLeaf", "layer"):
    if key not in node0:
        raise SystemExit(f"node missing {key}")

edge0 = edges[0]
for key in ("id", "source", "target"):
    if key not in edge0:
        raise SystemExit(f"edge missing {key}")

if not any(e.get("roleKind") for e in edges):
    raise SystemExit("expected a roleKind")

# Edge fields from the locator recogniser: optional, but typed when present.
CASES = {"locator", "root", "parameter"}
PRECISIONS = {"syntax", "typed"}
for e in edges:
    eid = e.get("id")
    case = e.get("containerCase")
    if case is not None and case not in CASES:
        raise SystemExit(f"edge {eid}: containerCase {case!r} not one of {sorted(CASES)}")
    precision = e.get("precision")
    if precision is not None and precision not in PRECISIONS:
        raise SystemExit(f"edge {eid}: precision {precision!r} not one of {sorted(PRECISIONS)}")
    if case is not None and precision is None:
        raise SystemExit(f"edge {eid}: containerCase without precision")
    advisory = e.get("advisory")
    if advisory is not None:
        if advisory != "whole_runtime":
            raise SystemExit(f"edge {eid}: advisory {advisory!r} is not whole_runtime")
        if case != "parameter":
            raise SystemExit(f"edge {eid}: advisory on a {case!r} edge, not parameter")
    fields = e.get("advisoryFields")
    if fields is not None:
        if advisory is None:
            raise SystemExit(f"edge {eid}: advisoryFields without advisory")
        if not isinstance(fields, list) or not all(isinstance(f, str) for f in fields):
            raise SystemExit(f"edge {eid}: advisoryFields must be a list of strings")
    for flag in ("wrongWay", "unclassified", "contract"):
        if flag in e and not isinstance(e[flag], bool):
            raise SystemExit(f"edge {eid}: {flag} must be a boolean")
