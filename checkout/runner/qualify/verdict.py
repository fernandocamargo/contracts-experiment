"""Classify parsed tool calls in execution order, retaining failed attempts."""
import json
from pathlib import Path
import re
import shlex


def shell_commands(command):
    try:
        lexer = shlex.shlex(command, posix=True, punctuation_chars=";&|()\n")
        lexer.whitespace = " \t\r"
        lexer.whitespace_split = True
        parts, part = [], []
        for token in lexer:
            if token and all(c in ";&|()\n" for c in token):
                parts.append((part, token))
                part = []
            else:
                part.append(token)
        parts.append((part, ";"))
    except ValueError:
        return
    previous, join, branches = None, ";", []
    for args, following in parts:
        if args[:1] == ["fi"]:
            if branches:
                branches.pop()
            args = args[1:]
        if args[:1] == ["else"] and branches:
            branches[-1][1] = True
            args = args[1:]
        condition = args[:1] == ["if"]
        if condition:
            args = args[1:]
            known = False if args == ["false"] else True if args in (["true"], [":"]) else None
            branches.append([known, False])
        scope = branches[:-1] if condition else branches
        inactive = any((known is False and not otherwise) or (known is True and otherwise)
                       for known, otherwise in scope)
        skipped = (join == "&&" and previous is False) or (join == "||" and previous is True)
        join = following
        if skipped or inactive:
            continue
        while args and (re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", args[0]) or
                        args[0] in ("env", "command", "then", "do")):
            args = args[1:]
        if not args:
            continue
        exe = Path(args[0]).name
        previous = False if exe == "false" else True if exe in ("true", ":") else None
        if exe in ("sh", "bash", "zsh") and len(args) > 2 and args[1] in ("-c", "-lc"):
            yield from shell_commands(args[2])
        else:
            yield args


def shell_actions(command):
    for args in shell_commands(command):
        exe = Path(args[0]).name
        read = exe in ("cat", "head", "tail", "less", "more") and any(not a.startswith("-") for a in args[1:])
        read |= exe == "sed" and not any(a.startswith("-i") for a in args[1:]) and len(args) >= 3
        edit = exe in ("tee", "touch", "cp", "mv", "patch") and len(args) >= 2
        edit |= exe == "sed" and any(a.startswith("-i") for a in args[1:])
        edit |= any(">" in a for a in args[1:]) and exe in ("cat", "printf", "echo")
        # A redirected cat writes a file; it does not demonstrate a file read.
        if exe == "cat" and any(">" in a for a in args[1:]):
            read = False
        if read:
            yield "read", args[1:]
        if edit:
            targets = args[1:]
            if exe in ("cat", "printf", "echo"):
                targets = []
                for index, arg in enumerate(args[1:], 1):
                    redirect = re.fullmatch(r"(?:\d*)>{1,2}(.*)", arg)
                    if redirect:
                        target = redirect[1] or (args[index + 1] if index + 1 < len(args) else "")
                        targets.append(target)
            elif exe == "cp":
                targets = args[-1:]
            yield "edit", targets
        go_args = args[1:]
        if go_args[:1] == ["-C"]:
            go_args = go_args[2:]
        if exe == "go" and go_args[:1] == ["test"]:
            yield "test", []


def bash_actions(command):
    kinds = {kind for kind, _ in shell_actions(command)}
    return tuple(kind in kinds for kind in ("read", "edit", "test"))


def test_output(output):
    if not isinstance(output, str):
        return False
    # A command in the input is intent; Go's output is evidence that it ran.
    if re.search(r"(?m)^(?:ok\s+\S+\s+|FAIL(?:\s|$)|\?\s+\S+\s+\[no test files\]|"
                 r"=== RUN\s|--- (?:PASS|FAIL|SKIP):|#\s+\S+|go: )", output):
        return True
    for line in output.splitlines():
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if isinstance(event, dict) and event.get("Package") and event.get("Action") in (
                "start", "run", "pass", "fail", "skip", "build-output", "build-fail"):
            return True
    return False


def solution_target(paths, solutions):
    return any(str(path).removeprefix("./") == name or str(path).endswith("/" + name)
               for path in paths if isinstance(path, str) for name in solutions)


def verdict(transcript, changed_files, solution_files, test_exit, agent_exit=0, timed_out=False):
    facts = {"read_file": False, "edit_file": False, "run_tests": False}
    events, by_id, malformed, steps = [], {}, 0, 0
    for line in transcript.splitlines():
        if not line.strip():
            continue
        try:
            event = json.loads(line)
        except ValueError:
            malformed += 1
            continue
        if not isinstance(event, dict):
            continue
        steps += event.get("type") == "step_start"
        if event.get("type") != "tool_use":
            continue
        part = event.get("part")
        if not isinstance(part, dict):
            continue
        call_id = part.get("callID") or part.get("id")
        # Lifecycle updates replace the prior state; independent calls without IDs stay separate.
        if call_id in by_id:
            events[by_id[call_id]] = None
        if call_id:
            by_id[call_id] = len(events)
        events.append(part)

    calls = []
    read_seen = edit_seen = ordered_edit = tested = cycle = False
    for part in filter(None, events):
        state = part.get("state")
        state = state if isinstance(state, dict) else {}
        tool, status = part.get("tool"), state.get("status", "unknown")
        given = state.get("input")
        given = given if isinstance(given, dict) else {}
        call = {"tool": tool, "status": status, "input": given, "output": state.get("output", ""),
                "read": False, "edit": False, "tests": False, "error": state.get("error")}
        if status != "completed":
            call["error"] = call["error"] or f"tool did not complete (status: {status})"
        actions = []
        if status == "completed" and not call["error"]:
            path = given.get("filePath") or given.get("path")
            if tool == "read" and path:
                actions.append(("read", [path]))
            elif tool in ("edit", "write", "apply_patch", "patch") and given:
                paths = [path] if path else []
                for patch in (given.get("patchText", ""), given.get("patch", "")):
                    if isinstance(patch, str):
                        paths.extend(re.findall(r"(?m)^\*\*\* (?:Update|Add|Delete) File: (.+)$", patch))
                actions.append(("edit", paths))
            elif tool in ("bash", "shell") and isinstance(given.get("command"), str):
                actions = list(shell_actions(given["command"]))
        solution_edits = [i for i, (kind, paths) in enumerate(actions)
                          if kind == "edit" and solution_target(paths, solution_files)]
        # shortcut: one combined output cannot place repeated tests across an edit; use separate calls to disambiguate.
        ambiguous_tests = solution_edits and any(kind == "test" for kind, _ in actions[:solution_edits[-1]])
        for kind, paths in actions:
            if kind == "read":
                call["read"] = facts["read_file"] = read_seen = True
            elif kind == "edit":
                call["edit"] = facts["edit_file"] = True
                edit_seen |= read_seen
                cycle = False
                if solution_target(paths, solution_files):
                    ordered_edit |= read_seen
                    tested = False
            elif test_output(call["output"]):
                call["tests"] = facts["run_tests"] = True
                cycle |= edit_seen
                tested |= ordered_edit
        calls.append(call)
        if ambiguous_tests:
            tested = False
    solution_changes = sorted(set(changed_files) & set(solution_files))
    read_edit_valid = ordered_edit and bool(solution_changes)
    tested_after_edit = read_edit_valid and tested
    return {**facts, "tool_cycle": cycle, "read_edit_valid": read_edit_valid,
            "tested_after_edit": tested_after_edit, "solution_changed": bool(solution_changes),
            "solution_changes": solution_changes, "changed_files": sorted(changed_files),
            "valid": tested_after_edit, "tool_calls": calls,
            "errored_calls": [call for call in calls if call["error"]], "steps": steps,
            "malformed_lines": malformed, "agent_exit": agent_exit, "timed_out": timed_out,
            "test_exit": test_exit, "tests_passed": test_exit == 0}
