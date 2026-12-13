"""Count executed, parsed tool calls, never tool-like prose."""
import json
from pathlib import Path
import re
import shlex


def bash_actions(command):
    read = edit = test = False
    # Split shell commands, retaining quoted arguments (including quoted prose).
    try:
        lexer = shlex.shlex(command, posix=True, punctuation_chars=";&|()\n")
        lexer.whitespace = " \t\r"
        lexer.whitespace_split = True
        parts, part = [], []
        for token in lexer:
            if token and all(c in ";&|()\n" for c in token):
                parts.append(part)
                part = []
            else:
                part.append(token)
        parts.append(part)
    except ValueError:
        return False, False, False
    for args in parts:
        while args and (re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", args[0]) or args[0] in ("env", "command")):
            args = args[1:]
        if not args:
            continue
        exe = Path(args[0]).name
        read |= exe in ("cat", "head", "tail", "less", "more") and any(not a.startswith("-") for a in args[1:])
        read |= exe == "sed" and not any(a.startswith("-i") for a in args[1:]) and len(args) >= 3
        edit |= exe in ("tee", "touch", "cp", "mv", "patch") and len(args) >= 2
        edit |= exe == "sed" and any(a.startswith("-i") for a in args[1:])
        edit |= any(">" in a for a in args[1:]) and exe in ("cat", "printf", "echo")
        # go -C directory test and go test are both real test invocations.
        go_args = args[1:]
        if len(go_args) >= 2 and go_args[0] == "-C":
            go_args = go_args[2:]
        test |= exe == "go" and go_args[:1] == ["test"]
    return read, edit, test


def verdict(transcript, changed_files, solution_files, test_exit, agent_exit=0, timed_out=False):
    facts = {"read_file": False, "edit_file": False, "run_tests": False}
    calls, malformed = [], 0
    seen = set()
    for line in transcript.splitlines():
        if not line.strip():
            continue
        try:
            event = json.loads(line)
        except ValueError:
            malformed += 1
            continue
        if not isinstance(event, dict) or event.get("type") != "tool_use":
            continue
        part = event.get("part") or {}
        if not isinstance(part, dict):
            continue
        state = part.get("state") or {}
        if not isinstance(state, dict):
            continue
        if state.get("status") != "completed" or not isinstance(state.get("input"), dict):
            continue
        call_id = part.get("callID") or part.get("id")
        if call_id and call_id in seen:
            continue
        seen.add(call_id)
        tool, given = part.get("tool"), state["input"]
        read = tool == "read" and bool(given.get("filePath") or given.get("path")) and state["status"] == "completed"
        edit = tool in ("edit", "write", "apply_patch", "patch") and bool(given) and state["status"] == "completed"
        test = False
        # OpenCode 2.4 names its shell tool "shell"; earlier versions named it "bash".
        if tool in ("bash", "shell") and isinstance(given.get("command"), str):
            read, edit, test = bash_actions(given["command"])
            # Bash reports a nonzero test exit in a completed tool call too.
            read &= state["status"] == "completed"
            edit &= state["status"] == "completed"
        for key, found in zip(facts, (read, edit, test)):
            facts[key] |= found
        calls.append({"tool": tool, "status": state["status"], "input": given,
                      "read": read, "edit": edit, "tests": test})
    solution_changes = sorted(set(changed_files) & set(solution_files))
    cycle = all(facts.values())
    return {**facts, "tool_cycle": cycle, "solution_changed": bool(solution_changes),
            "solution_changes": solution_changes, "changed_files": sorted(changed_files),
            "valid": cycle and bool(solution_changes), "tool_calls": calls,
            "malformed_lines": malformed, "agent_exit": agent_exit, "timed_out": timed_out,
            "test_exit": test_exit, "tests_passed": test_exit == 0}
