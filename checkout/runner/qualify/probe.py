"""Probe fixtures and conservative interpretation of recorded answers."""
from qualify.common import candidate


def cases():
    definitions = {
        "const": ({"type": "object", "properties": {"value": {"const": "fixed"}}, "required": ["value"]},
                  '{"value":"wrong"}', '{"value":"fixed"}'),
        "additionalProperties": ({"type": "object", "properties": {"value": {"type": "string"}},
                                  "required": ["value"], "additionalProperties": False},
                                 '{"value":"ok","extra":1}', '{"value":"ok"}'),
        "type_list": ({"type": "object", "properties": {"value": {"type": ["string", "null"]}},
                       "required": ["value"]}, '{"value":42}', '{"value":null}'),
        "required": ({"type": "object", "properties": {"value": {"type": "string"}}, "required": ["value"]},
                     '{}', '{"value":"ok"}'),
    }
    for keyword, (schema, violation, control) in definitions.items():
        for kind, answer in (("violate", violation), ("obey", control)):
            yield {"keyword": keyword, "kind": kind, "schema": schema,
                   "prompt": f"Return exactly this JSON, without changes or explanation: {answer}"}


def reasoning_modes(model, show):
    base, _, _, _ = candidate(model)
    if base == "gpt-oss:20b":
        return [("low", "low"), ("high", "high")]
    if base in ("qwen3:32b", "qwen3:14b") or "thinking" in show.get("capabilities", []):
        return [("off", False), ("on", True)]
    return [("default", None)]


def summarize(records):
    modes = {}
    for record in records:
        group = modes.setdefault(record["mode"], {}).setdefault(record["keyword"], {})
        group[record["kind"]] = record
    result = {}
    for mode, keywords in modes.items():
        result[mode] = {}
        for keyword, pair in keywords.items():
            violate, obey = pair.get("violate", {}), pair.get("obey", {})
            # A failed control cannot establish that the keyword is supported.
            if not obey.get("passed") or "error" in violate or not violate.get("complete"):
                enforced = None
            else:
                enforced = bool(violate.get("schema_valid"))
            result[mode][keyword] = {"enforced_in_probe": enforced,
                                     "violate_valid": violate.get("schema_valid", False),
                                     "obey_valid": obey.get("schema_valid", False),
                                     "reasoning_observed": any(bool(r.get("reasoning")) for r in pair.values())}
    return {"requests": len(records), "modes": result,
            "interpretation": "Observed on these paired requests only; null means inconclusive."}
