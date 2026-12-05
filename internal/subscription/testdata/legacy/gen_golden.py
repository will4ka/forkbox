#!/usr/bin/env python3
"""Generate golden outputs from the legacy python parser (testdata only)."""
import importlib.util
import json
import os
import sys
from importlib.machinery import SourceFileLoader

HERE = os.path.dirname(os.path.abspath(__file__))
LOADER = SourceFileLoader(
    "legacy_parse_subscription", os.path.join(HERE, "parse-subscription")
)
SPEC = importlib.util.spec_from_loader("legacy_parse_subscription", LOADER)
legacy = importlib.util.module_from_spec(SPEC)
LOADER.exec_module(legacy)

inputs = sorted(f for f in os.listdir(HERE) if f.startswith("in-") and f.endswith(".txt"))
if len(inputs) < 10:
    sys.exit("need at least 10 in-*.txt files")

for i, name in enumerate(inputs):
    with open(os.path.join(HERE, name), "r", encoding="utf-8") as f:
        data = f.read()
    nodes = legacy.parse_subscription_data(data)
    with open(os.path.join(HERE, "golden-%d.json" % i), "w", encoding="utf-8") as f:
        json.dump(nodes, f, sort_keys=True, indent=1)
        f.write("\n")
print("wrote %d golden files" % len(inputs))
