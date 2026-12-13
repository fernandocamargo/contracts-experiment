"""A fresh agent-owned cell, using the bare runner's provider and budgets."""
import sys
from pathlib import Path
if __name__ == "__main__":
    sys.path[0] = str(Path(__file__).resolve().parent.parent)

import difflib
import json
import os
import pwd
import shutil
import signal
import subprocess
import tempfile
import time

from qualify.common import HERE, ROOT, candidate, fresh_output, pod_only, write_json
from qualify.verdict import verdict
from model_settings import DENIED_TOOLS, opencode_models


def opencode_settings(model, steps):
    candidate(model)
    shared = json.loads((ROOT / "arms/a/harness/opencode.json").read_text())
    guarded = ["checkout/platform/**", "checkout/TEAM-RULES.md", "checkout/arms/b/factory/**",
               "checkout/arms/b/cmd/**", "checkout/arms/b/REFERENCE.md", "**/zz_generated.go",
               "**/feature.json", "opencode.json"]
    permission = {kind: {"*": "allow", **dict.fromkeys(guarded, "deny")} for kind in ("edit", "write")}
    permission["external_directory"] = "deny"
    permission.update(dict.fromkeys(DENIED_TOOLS, "deny"))
    permission["bash"] = {"*": "allow", "git push*": "deny", "curl *": "deny", "wget *": "deny", "rm -rf /*": "deny"}
    for path in ("checkout/platform", "checkout/TEAM-RULES.md", "checkout/arms/b/factory",
                 "checkout/arms/b/cmd", "checkout/arms/b/plus", "zz_generated.go", "feature.json"):
        permission["bash"][f"*>*{path}*"] = "deny"
        if path != "checkout/TEAM-RULES.md":
            permission["bash"][f"*sed -i*{path}*"] = "deny"
    provider = shared["provider"]
    provider["ollama"]["models"].update(opencode_models())
    return {"$schema": "https://opencode.ai/config.json", "lsp": False, "mcp": {},
            "permission": permission, "agents": {"build": {"steps": steps}}, "provider": provider,
            "experimental": {"full_codemode": False, "codemode_vm": False,
                             "codemode_repl": False, "codemode_agents": False}}


def terminate_group(process):
    try:
        os.killpg(process.pid, signal.SIGTERM)
        process.wait(timeout=5)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()
    except ProcessLookupError:
        pass
    # Also stop children that outlived their parent.
    try:
        os.killpg(process.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def file_diff(before, after):
    names = {str(p.relative_to(root)) for root in (before, after) for p in root.rglob("*") if p.is_file()}
    changed, patches = [], []
    for name in sorted(names):
        a, b = before / name, after / name
        old = a.read_bytes() if a.is_file() else b""
        new = b.read_bytes() if b.is_file() and not b.is_symlink() else b""
        if old != new or a.exists() != b.exists():
            changed.append(name)
            patches.extend(difflib.unified_diff(old.decode(errors="replace").splitlines(True),
                                                new.decode(errors="replace").splitlines(True),
                                                fromfile="a/" + name, tofile="b/" + name))
    return changed, "".join(patches)


def check_versions():
    version = subprocess.check_output(["opencode", "--version"], text=True).strip().split()
    if not version or version[-1].removeprefix("v") != "2.4.0":
        raise SystemExit("OpenCode 2.4.0 required")
    if "go1.27.5 " not in subprocess.check_output(["go", "version"], text=True):
        raise SystemExit("Go 1.27.5 required")


def run(model, exercise, out):
    if os.geteuid() != 0:
        raise SystemExit("Run as root: the exercise executes as user agent.")
    if not str(ROOT).startswith("/root/"):
        raise SystemExit("Keep the repository under /root, outside agent access (linux/setup.sh).")
    check_versions()
    entries = json.loads((HERE / "exercises.json").read_text())["exercises"]
    entry = next((e for e in entries if e["exercise"] == exercise), None)
    if entry is None:
        raise ValueError(f"unknown exercise: {exercise}")
    _, alias, _, _ = candidate(model)
    seconds, steps = int(os.environ.get("LIMIT", 900)), int(os.environ.get("STEPS", 250))
    if seconds <= 0 or steps <= 0:
        raise ValueError("positive LIMIT and STEPS required")
    write_json(out / "budget.json", {"steps": steps, "seconds": seconds})
    workroot = Path(os.environ.get("WORKROOT", "/srv/cells"))
    workroot.mkdir(parents=True, exist_ok=True)
    cell = Path(tempfile.mkdtemp(prefix="qualification-", dir=workroot))
    cell.chmod(0o755)
    work, home = cell / "work", cell / "home"
    pristine = HERE / "exercises" / exercise
    shutil.copytree(pristine, work)
    home.mkdir()
    write_json(work / "opencode.json", opencode_settings(model, steps))
    shutil.copy2(work / "opencode.json", out / "opencode.json")
    # The same opening as the experiment's prompts (run.sh: "You work in a Go service."), #1499.
    prompt = "You work in a Go repository. Solve this exercise.\n\n" + (work / "prompt.md").read_text() + (
        "\nWork with your tools now: read the files you need, edit the code, and run the tests. "
        "Do not stop to describe a plan. Do not stop until go test ./... passes.\n")
    (out / "spec.md").write_text(prompt)
    account = pwd.getpwnam("agent")
    for p in [cell, *cell.rglob("*")]:
        os.chown(p, account.pw_uid, account.pw_gid)
    shared = Path(os.environ.get("SHARED_GO", "/srv/go"))
    for p in (shared / "gopath", shared / "gocache", cell / "tmp"):
        p.mkdir(parents=True, exist_ok=True)
        os.chown(p, account.pw_uid, account.pw_gid)
    for p in shared.rglob("*"):
        os.chown(p, account.pw_uid, account.pw_gid, follow_symlinks=False)
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "USER": "agent", "LOGNAME": "agent",
           "OPENCODE_DISABLE_CLAUDE_CODE": "1", "GOPATH": str(shared / "gopath"),
           "GOCACHE": str(shared / "gocache"), "TMPDIR": str(cell / "tmp"),
           "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOWORK": "off", "GOENV": "off"}
    command = ["runuser", "-u", "agent", "--", "env", *[f"{k}={v}" for k, v in env.items()],
               "opencode", "run", "--model", "ollama/" + alias, "--auto", "--standalone", "--archived",
               "--format", "json", prompt]
    write_json(out / "command.json", command)
    (out / "agent").mkdir()
    start, timed_out = time.monotonic(), False
    try:
        with (out / "agent/transcript.jsonl").open("w") as stdout, (out / "agent.out").open("w") as stderr:
            process = subprocess.Popen(command, cwd=work, stdout=stdout, stderr=stderr, start_new_session=True,
                                       env={"PATH": os.environ["PATH"], "HOME": "/root"})
            try:
                status = process.wait(timeout=seconds)
            except subprocess.TimeoutExpired:
                timed_out = True
                terminate_group(process)
                status = 124
            finally:
                terminate_group(process)
        elapsed = round(time.monotonic() - start, 3)
        for p in [cell, *cell.rglob("*")]:
            os.chown(p, 0, 0, follow_symlinks=False)
        cell.chmod(0o700)
        changed, patch = file_diff(pristine, work)
        (out / "diff.patch").write_text(patch)
        write_json(out / "changed-files.json", changed)
        # Restore the public test files and go.mod in a separate grading copy.
        # Agent edits to tests remain in the diff, but cannot turn a failure into a pass.
        grading = cell / "grading"
        shutil.copytree(work, grading, symlinks=True)
        for name in ["go.mod", *entry["test_files"]]:
            target = grading / name
            if target.is_symlink():
                target.unlink()
            shutil.copy2(pristine / name, target)
        test_env = {**os.environ, **env, "HOME": "/root"}
        with (out / "go-test.jsonl").open("w") as stream:
            result = subprocess.Popen(["go", "test", "-count=1", "-timeout", "120s", "-json", "./..."],
                                      cwd=grading, env=test_env, stdout=stream, stderr=subprocess.STDOUT,
                                      start_new_session=True)
            try:
                test_exit = result.wait(timeout=180)
            except subprocess.TimeoutExpired:
                terminate_group(result)
                test_exit = 124
        record = verdict((out / "agent/transcript.jsonl").read_text(), changed, entry["solution_files"],
                         test_exit, status, timed_out)
        record.update(model=alias, exercise=exercise, seconds=elapsed, step_budget=steps,
                      limit_seconds=seconds)
        write_json(out / "verdict.json", record)
        shutil.move(str(work), out / "work")
        return record
    finally:
        shutil.rmtree(cell)


if __name__ == "__main__":
    if len(sys.argv) != 4:
        raise SystemExit("usage: run.sh <model> <exercise> <out>")
    pod_only()
    run(sys.argv[1], sys.argv[2], fresh_output(sys.argv[3]))
