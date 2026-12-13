"""Shared qualification records and native Ollama requests."""
import copy
import json
import os
from pathlib import Path
import platform
import subprocess
import time
import urllib.error
import urllib.request

from jsonschema import Draft202012Validator
from model_settings import SETTINGS

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
CANDIDATE_ALIASES = {
    # Small-candidate order fixed before any run (#1548).
    "qwen3:14b": "qwen3:14b-nothink-32k",
    "qwen3:4b-instruct-2507-q4_K_M": "qwen3:4b-instruct-2507-32k",
    "qwen2.5-coder:7b": "qwen2.5-coder:7b-32k",
    "qwen3:8b": "qwen3:8b-nothink-32k",
    # Retained for round-2 reproduction, outside the small-candidate shortlist.
    "qwen2.5-coder:14b": "qwen2.5-coder:14b-32k",
    "qwen3:32b": "qwen3:32b-nothink-32k",
    "mistral-small3.2:24b": "mistral-small3.2:24b-32k",
    # Retained for round-1 records and format probes, outside the round-2 shortlist.
    "gpt-oss:20b": "gpt-oss:20b-low-64k",
    "rnj-1:8b": "rnj-1:8b-32k",
    # The admitted middle model is available for calibration and format probes.
    "qwen3-coder:30b": "qwen3-coder:30b-64k",
}
CANDIDATES = {base: (alias, SETTINGS[alias]["context"], SETTINGS[alias]["think"])
              for base, alias in CANDIDATE_ALIASES.items()}
CALIBRATION_MODELS = ("gpt-oss:20b-64k", "qwen3-coder:30b-64k")
CALIBRATION_FILE = ROOT / "runs/checkout/qualification/calibration.json"


def candidate(model):
    model = model.removeprefix("ollama/")
    for base, settings in CANDIDATES.items():
        if model in (base, settings[0]):
            return base, settings[0], settings[1], settings[2]
    if model in SETTINGS:
        settings = SETTINGS[model]
        return model.rsplit("-", 1)[0], model, settings["context"], settings["think"]
    raise ValueError(f"unknown qualification model: {model}")


def write_json(path, value):
    Path(path).write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n")


def fresh_output(path):
    path = Path(path).resolve()
    path.mkdir(parents=True, exist_ok=False)
    return path


def pod_only():
    if platform.system() != "Linux":
        raise SystemExit("Measurements run only on the Linux pod.")
    version = api("/api/version")["version"]
    if version != "0.30.10":
        raise SystemExit(f"Ollama 0.30.10 required, found {version}")


def api(path, body=None):
    host = os.environ.get("OLLAMA_HOST", "http://127.0.0.1:11434").rstrip("/")
    if not host.startswith(("http://", "https://")):
        host = "http://" + host
    raw = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(host + path, data=raw,
                                     headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=3600) as response:
            value = json.load(response)
    except urllib.error.HTTPError as error:
        raise RuntimeError(f"HTTP {error.code}: {error.read().decode(errors='replace')}") from error
    if "error" in value:
        raise RuntimeError(value["error"])
    return value


def fill_schema(slots):
    schema = json.loads((HERE / "fill.schema.json").read_text())
    names = [slot["name"] for slot in slots]
    if not names or len(names) != len(set(names)):
        raise ValueError("fill slots must be nonempty and unique")
    schema["properties"]["functions"] = {
        "type": "object", "additionalProperties": False, "required": names,
        "properties": {slot["name"]: {"type": ["string", "null"] if slot["optional"] else "string"}
                       for slot in slots},
    }
    return schema


def answer_record(request):
    record = {"request": copy.deepcopy(request)}
    start = time.monotonic()
    try:
        response = api("/api/chat", request)
        record["response"] = response
        record["answer"] = response.get("message", {}).get("content", "")
        record["reasoning"] = response.get("message", {}).get("thinking", "")
        try:
            value = json.loads(record["answer"])
            errors = sorted(Draft202012Validator(request["format"]).iter_errors(value),
                            key=lambda e: str(list(e.path)))
            record["schema_errors"] = [e.message for e in errors]
            record["schema_valid"] = not errors
        except ValueError as error:
            record.update(schema_valid=False, schema_errors=[str(error)])
        record["complete"] = response.get("done") is True and response.get("done_reason") != "length"
    except (OSError, ValueError, RuntimeError) as error:
        record.update(error=str(error), schema_valid=False, complete=False)
    record["passed"] = record["schema_valid"] and record["complete"]
    record["seconds"] = round(time.monotonic() - start, 3)
    return record


def chat_request(model, prompt, schema, think=None):
    _, alias, context, default_think = candidate(model)
    request = {"model": alias, "messages": [{"role": "user", "content": prompt}],
               "stream": False, "format": schema, "keep_alive": "1h",
               "options": {"num_ctx": context, "num_predict": 8192}}
    if think is not None or default_think is not None:
        request["think"] = default_think if think is None else think
    return request


def capture(command, path):
    try:
        result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                text=True, timeout=60)
        Path(path).write_text(result.stdout)
        return result.returncode, result.stdout
    except (OSError, subprocess.TimeoutExpired) as error:
        Path(path).write_text(str(error) + "\n")
        return 1, str(error)
