// Way B+'s OpenCode plugin, the same shape as way A's:
// 1. Guardrail: denies edits/writes and destructive bash writes to the platform, the rules, and the factory.
// 2. Post-edit hook: after any edit/write to a .go file, runs the generator (the build's check of the contracts),
//    then `go build`, then contractcheck, and appends compact diagnostics to the tool result.
import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";

const PROTECTED_PREFIXES = [
  "checkout/platform/",
  "checkout/TEAM-RULES.md",
  "checkout/arms/b/factory/",
  "checkout/arms/b/cmd/",
  "checkout/arms/b/plus/",
  "checkout/arms/b/REFERENCE.md",
  "AGENTS.md",
  "opencode.json",
  ".opencode/",
];

function isTeamOwned(target: string): boolean {
  return target.endsWith("feature.json") || target.endsWith("zz_generated.go");
}

const MAX_LINES = 35;

function isProtectedPath(target: string, cwd: string): boolean {
  const rel = path.isAbsolute(target) ? path.relative(cwd, target) : target;
  const normalized = rel.replaceAll("\\", "/").replace(/^\.\//, "");
  return isTeamOwned(normalized) || PROTECTED_PREFIXES.some(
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

function run(cwd: string, command: string, args: string[], label: string): string | null {
  try {
    execFileSync(command, args, { cwd, encoding: "utf8", timeout: 60_000, stdio: ["ignore", "pipe", "pipe"] });
    return null;
  } catch (err: unknown) {
    const e = err as { stdout?: string; stderr?: string };
    return capLines(`POST-EDIT ${label} FAILED:\n` + `${e.stdout ?? ""}${e.stderr ?? ""}`.trim());
  }
}

function runFastChecks(cwd: string): string {
  // Short-circuit: the generator first (it names the contract and its signature), then the compiler, then the linter.
  const generated = run(path.join(cwd, "checkout/arms/b"), "go", ["generate", "./features"], "`go generate ./features`");
  if (generated) return generated;
  const built = run(cwd, "go", ["build", "./..."], "`go build ./...`");
  if (built) return built;
  const cachedBin = path.join(cwd, ".opencode", "bin", "contractcheck");
  const linted = existsSync(cachedBin)
    ? run(cwd, cachedBin, ["checkout/arms/b/features"], "`contractcheck`")
    : run(cwd, "go", ["run", "./checkout/arms/b/plus/contractcheck", "checkout/arms/b/features"], "`contractcheck`");
  if (linted) return linted;
  return "\n[harness post-edit check] go generate: OK | go build: OK | contractcheck: 0 findings";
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

export default function checkoutWayBPlusPlugin(ctx: PluginContext) {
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
