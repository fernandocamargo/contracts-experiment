// OpenCode v2.4 server plugin (Survey 2 F1, T7, M1):
// 1. Guardrail: permission.evaluate hook denies edit/patch and mutating shell commands
//    targeting protected platform, rules, and harness paths (defense in depth behind opencode.json).
// 2. Post-edit hook: tool.execute.after runs asynchronous `go build` (or `go test -run=^$`
//    for *_test.go) and pre-built `rulecheck` on the touched package after edit/write/patch of .go files,
//    appending a compact diagnostic block to event.result.content.
import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { promisify } from "node:util";

const runFile = promisify(execFile);

const PROTECTED_PREFIXES = [
  "checkout/platform/",
  "checkout/TEAM-RULES.md",
  "arms/a/harness/",
  "AGENTS.md",
  "opencode.json",
  ".opencode/",
];

const MAX_LINES = 25;

function isProtectedPath(target: string, cwd: string): boolean {
  const rel = path.isAbsolute(target) ? path.relative(cwd, target) : target;
  const normalized = rel.replaceAll("\\", "/").replace(/^\.\//, "");
  return PROTECTED_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(prefix),
  );
}

function bashMutatesProtected(command: string): boolean {
  const mutator = /(?:>>?|\b(?:rm|mv|cp|tee|chmod|truncate|install)\b|\bsed\s+-i\b|\bperl\s+-i\b)/;
  if (!mutator.test(command)) return false;
  return PROTECTED_PREFIXES.some((prefix) => command.includes(prefix.replace(/\/$/, "")));
}

function capLines(header: string, text: string): string {
  const trimmed = text.trim();
  const lines = trimmed ? trimmed.split("\n") : [];
  const capped =
    lines.length > MAX_LINES
      ? [...lines.slice(0, MAX_LINES), `... (${lines.length - MAX_LINES} more lines truncated)`]
      : lines;
  return `[harness post-edit check] ${header}` + (capped.length ? `\n${capped.join("\n")}` : "");
}

function extractPatchPaths(patchText: string): { all: string[]; goFiles: string[] } {
  const all: string[] = [];
  const regex = /^\*\*\* (?:Update File|Add File|Delete File|Move to):[ \t]+(.+?)[ \t]*$/gm;
  let match: RegExpExecArray | null;
  while ((match = regex.exec(patchText)) !== null) {
    const file = match[1].trim();
    if (file) all.push(file);
  }
  return { all, goFiles: all.filter((f) => f.endsWith(".go")) };
}

function packageTargets(goFiles: string[], cwd: string): string[] {
  const dirs = new Set<string>();
  for (const file of goFiles) {
    const abs = path.isAbsolute(file) ? file : path.resolve(cwd, file);
    const dir = path.dirname(abs);
    if (!existsSync(dir)) continue;
    const rel = path.relative(cwd, dir).replaceAll("\\", "/");
    if (rel.startsWith("..")) continue;
    dirs.add(rel === "" || rel === "." ? "." : `./${rel}`);
  }
  return dirs.size > 0 ? [...dirs] : ["./..."];
}

async function runFastChecks(cwd: string, goFiles: string[], isPatch: boolean): Promise<string> {
  const targets = packageTargets(goFiles, cwd);
  const label = targets.join(" ");
  const hasTest = goFiles.some((f) => f.endsWith("_test.go"));
  const hasNonTest = isPatch || goFiles.some((f) => !f.endsWith("_test.go"));

  const buildArgs = hasTest ? ["test", "-run=^$", ...targets] : ["build", ...targets];
  const buildLabel = hasTest ? `go test -run=^$ ${label}` : `go build ${label}`;

  // Short-circuit: if compilation fails, skip rulecheck to avoid duplicate syntax noise.
  try {
    await runFile("go", buildArgs, {
      cwd,
      encoding: "utf8",
      timeout: 30_000,
      maxBuffer: 2 * 1024 * 1024,
    });
  } catch (err: unknown) {
    const e = err as { stdout?: string; stderr?: string; message?: string };
    const text = `${e.stdout ?? ""}${e.stderr ?? ""}`.trim() || String(e.message ?? err);
    return capLines(`${buildLabel} FAILED:`, text);
  }

  if (!hasNonTest) {
    return `[harness post-edit check] ${buildLabel}: OK`;
  }

  const lintTarget = targets.length === 1 && targets[0] !== "./..." ? targets[0] : ".";
  const cachedBin = path.join(cwd, ".opencode", "bin", "rulecheck");
  const lintCmd = existsSync(cachedBin) ? cachedBin : "go";
  const lintArgs = existsSync(cachedBin)
    ? [lintTarget]
    : ["run", "./arms/a/harness/tools/rulecheck/cmd/rulecheck", lintTarget];

  try {
    await runFile(lintCmd, lintArgs, {
      cwd,
      encoding: "utf8",
      timeout: 20_000,
      maxBuffer: 2 * 1024 * 1024,
    });
  } catch (err: unknown) {
    const e = err as { stdout?: string; stderr?: string; message?: string };
    const text = `${e.stdout ?? ""}${e.stderr ?? ""}`.trim() || String(e.message ?? err);
    return capLines(`rulecheck (${lintTarget}) VIOLATIONS:`, text);
  }

  return `[harness post-edit check] ${buildLabel}: OK | rulecheck (${lintTarget}): 0 findings`;
}

interface ToolResult {
  output?: string;
  content?: string | Array<{ type: string; text?: string; [key: string]: unknown }>;
  metadata?: Record<string, unknown>;
}

interface ToolAfterEvent {
  tool: string;
  input?: Record<string, unknown>;
  status: "completed" | "error";
  result?: ToolResult;
}

interface PermissionEvent {
  action: string;
  resources: readonly string[];
  effect: "allow" | "ask" | "deny";
  message?: string;
}

interface PluginContext {
  location?: { directory?: string };
  tool: {
    hook: (
      name: "execute.before" | "execute.after",
      handler: (event: ToolAfterEvent) => void | Promise<void>,
    ) => Promise<unknown>;
  };
  permission: {
    hook: (
      name: "evaluate",
      handler: (event: PermissionEvent) => void | Promise<void>,
    ) => Promise<unknown>;
  };
}

function appendReport(result: ToolResult | undefined, report: string): ToolResult {
  const prev = result ?? {};
  if (Array.isArray(prev.content)) {
    return { ...prev, content: [...prev.content, { type: "text", text: report }] };
  }
  if (typeof prev.content === "string") {
    return { ...prev, content: `${prev.content}\n${report}` };
  }
  if (typeof prev.output === "string") {
    return {
      ...prev,
      content: [
        { type: "text", text: prev.output },
        { type: "text", text: report },
      ],
    };
  }
  return { ...prev, content: [{ type: "text", text: report }] };
}

export default {
  id: "way-a.check-after-edit",
  async setup(ctx: PluginContext) {
    const directory = ctx.location?.directory ?? process.cwd();

    await ctx.permission.hook("evaluate", (event) => {
      const resources = Array.isArray(event.resources) ? event.resources : [];
      if (event.action === "edit") {
        for (const res of resources) {
          if (isProtectedPath(String(res), directory)) {
            event.effect = "deny";
            event.message = `Protected path cannot be edited: ${res}`;
            return;
          }
        }
        return;
      }
      if (event.action === "shell") {
        for (const cmd of resources) {
          if (bashMutatesProtected(String(cmd))) {
            event.effect = "deny";
            event.message = "Shell command attempts to modify a protected harness, rules, or platform path.";
            return;
          }
        }
      }
    });

    await ctx.tool.hook("execute.after", async (event) => {
      if (event.status !== "completed") return;
      if (event.tool !== "edit" && event.tool !== "write" && event.tool !== "patch") return;

      let goFiles: string[] = [];
      let isPatch = false;

      if (event.tool === "patch") {
        isPatch = true;
        const patchText = String(event.input?.patchText ?? "");
        const parsed = extractPatchPaths(patchText);
        if (parsed.all.length > 0 && parsed.goFiles.length === 0) return;
        goFiles = parsed.goFiles;
      } else {
        const target = String(event.input?.path ?? "");
        if (!target.endsWith(".go")) return;
        goFiles = [target];
      }

      const report = await runFastChecks(directory, goFiles, isPatch);
      event.result = appendReport(event.result, report);
    });
  },
};
