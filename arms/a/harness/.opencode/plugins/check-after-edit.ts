// OpenCode v2.4+ server plugin:
// 1. Guardrail: denies edits/writes and destructive bash writes to platform, rules, and harness files (Survey §2.13).
// 2. Post-edit hook: after any edit/write to a .go file, runs fast `go build` and (if build passes)
//    pre-built `rulecheck`, appending compact diagnostics directly to the tool result (Survey §2.10).
import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";

const PROTECTED_PREFIXES = [
  "checkout/platform/",
  "checkout/TEAM-RULES.md",
  "arms/a/harness/",
  "AGENTS.md",
  "opencode.json",
  ".opencode/",
];

const MAX_LINES = 35;

function isProtectedPath(target: string, cwd: string): boolean {
  const rel = path.isAbsolute(target) ? path.relative(cwd, target) : target;
  const normalized = rel.replaceAll("\\", "/").replace(/^\.\//, "");
  return PROTECTED_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(prefix),
  );
}

function bashMutatesProtected(command: string): boolean {
  const mutator = /(?:>>?|\b(?:rm|mv|cp|tee|chmod|truncate)\b|\bsed\s+-i\b|\bperl\s+-i\b)/;
  if (!mutator.test(command)) return false;
  return PROTECTED_PREFIXES.some((prefix) => command.includes(prefix.replace(/\/$/, "")));
}

function capLines(text: string): string {
  const lines = text.split("\n");
  const capped =
    lines.length > MAX_LINES
      ? [...lines.slice(0, MAX_LINES), `... (${lines.length - MAX_LINES} more lines truncated)`]
      : lines;
  return "\n[harness post-edit check]\n" + capped.join("\n");
}

function runFastChecks(cwd: string): string {
  // Short-circuit: if go build fails, skip rulecheck to avoid duplicate syntax/parse noise.
  try {
    execFileSync("go", ["build", "./..."], {
      cwd,
      encoding: "utf8",
      timeout: 30_000,
      stdio: ["ignore", "pipe", "pipe"],
    });
  } catch (err: unknown) {
    const e = err as { stdout?: string; stderr?: string };
    const text = `${e.stdout ?? ""}${e.stderr ?? ""}`.trim();
    return capLines("POST-EDIT `go build ./...` FAILED:\n" + text);
  }

  const cachedBin = path.join(cwd, ".opencode", "bin", "rulecheck");
  const lintCmd = existsSync(cachedBin) ? cachedBin : "go";
  const lintArgs = existsSync(cachedBin)
    ? ["."]
    : ["run", "./arms/a/harness/tools/rulecheck/cmd/rulecheck", "."];

  try {
    execFileSync(lintCmd, lintArgs, {
      cwd,
      encoding: "utf8",
      timeout: 30_000,
      stdio: ["ignore", "pipe", "pipe"],
    });
  } catch (err: unknown) {
    const e = err as { stdout?: string; stderr?: string };
    const text = `${e.stdout ?? ""}${e.stderr ?? ""}`.trim();
    return capLines("POST-EDIT `rulecheck` VIOLATIONS:\n" + text);
  }

  return "\n[harness post-edit check] go build: OK | rulecheck: 0 findings";
}

interface PluginContext {
  directory?: string;
  tool?: {
    hook?: (
      name: string,
      handler: (event: {
        tool?: string;
        args?: Record<string, unknown>;
        result?: string;
      }) => void | Promise<void>,
    ) => void;
  };
  permission?: {
    hook?: (
      name: string,
      handler: (event: {
        tool?: string;
        path?: string;
        args?: Record<string, unknown>;
        decision?: string;
      }) => void | Promise<void>,
    ) => void;
  };
}

export default function checkoutWayAPlugin(ctx: PluginContext) {
  const cwd = ctx.directory ?? process.cwd();

  ctx.permission?.hook?.("evaluate", (event) => {
    if (event.tool === "edit" || event.tool === "write") {
      const rawPath = String(
        event.path ?? event.args?.filePath ?? event.args?.path ?? "",
      );
      if (rawPath && isProtectedPath(rawPath, cwd)) {
        event.decision = "deny";
      }
      return;
    }
    if (event.tool === "bash") {
      const cmd = String(event.args?.command ?? event.args?.cmd ?? "");
      if (cmd && bashMutatesProtected(cmd)) {
        event.decision = "deny";
      }
    }
  });

  ctx.tool?.hook?.("execute.after", (event) => {
    if (event.tool !== "edit" && event.tool !== "write") return;
    const rawPath = String(
      event.args?.filePath ?? event.args?.path ?? "",
    );
    if (!rawPath.endsWith(".go")) return;
    const report = runFastChecks(cwd);
    event.result = `${event.result ?? ""}${report}`;
  });
}
