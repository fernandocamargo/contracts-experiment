// Way B+'s after-edit check, in OpenCode 2.4's plugin shape (the second harness survey, F1): the default export is an
// object with an id and setup(ctx), and the hook is registered with ctx.tool.hook("execute.after", ...).
//
// After an edit, a write or a patch to a Go file, it runs the generator (the build's check of the contracts), then
// `go build`, then contractcheck, and appends a short report to the tool's result. The checks run asynchronously, so the
// server is never blocked. The guard of protected files is the configuration's deny rules, which OpenCode 2.4 enforces
// before any plugin runs (F2, test T4).
import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { appendFile } from "node:fs/promises";
import path from "node:path";
import { promisify } from "node:util";

const execute = promisify(execFile);
const MAX_LINES = 35;
const TIMEOUT = 60_000;

type Content = { type: string; text?: string };
type ToolEvent = {
  tool: string;
  status: "completed" | "error";
  input?: { path?: unknown; patchText?: unknown };
  result?: { output?: string; content?: string | Content[]; metadata?: unknown };
};
type Context = {
  location: { directory: string };
  tool: { hook: (name: "execute.after", handler: (event: ToolEvent) => Promise<void>) => Promise<void> };
};

export function cap(text: string): string {
  const lines = text.trim().split("\n");
  const kept = lines.length > MAX_LINES ? [...lines.slice(0, MAX_LINES), `... (${lines.length - MAX_LINES} more lines)`] : lines;
  return kept.join("\n");
}

type Step = { name: string; ms: number; ok: boolean };

export async function check(directory: string, command: string, args: string[], label: string, steps: Step[] = []): Promise<string | null> {
  const begin = Date.now();
  try {
    await execute(command, args, { cwd: directory, timeout: TIMEOUT });
    steps.push({ name: label, ms: Date.now() - begin, ok: true });
    return null;
  } catch (error) {
    steps.push({ name: label, ms: Date.now() - begin, ok: false });
    const failure = error as { stdout?: string; stderr?: string; message?: string };
    const output = `${failure.stdout ?? ""}${failure.stderr ?? ""}`.trim() || (failure.message ?? "");
    return `${label} FAILED:\n${cap(output)}`;
  }
}

export async function checkContracts(directory: string, files: string[], steps: Step[] = []): Promise<string> {
  const generated = await check(path.join(directory, "checkout/arms/b"), "go", ["generate", "./features"], "go generate ./features", steps);
  if (generated) return generated;
  const built = await check(directory, "go", ["build", "./..."], "go build ./...", steps);
  if (built) return built;
  // An edited test file: compile its package's tests too, so a test's syntax error shows at once (#1407).
  const tests = [...new Set(files.filter((file) => file.endsWith("_test.go")).map((file) => `./${path.dirname(file)}`))];
  if (tests.length > 0) {
    const compiled = await check(directory, "go", ["test", "-run", "^$", ...tests], "go test -run ^$", steps);
    if (compiled) return compiled;
  }
  const binary = path.join(directory, ".opencode", "bin", "contractcheck");
  const linted = existsSync(binary)
    ? await check(directory, binary, ["checkout/arms/b/features"], "contractcheck", steps)
    : await check(directory, "go", ["run", "./checkout/arms/b/plus/contractcheck", "checkout/arms/b/features"], "contractcheck", steps);
  return linted ?? "go generate: OK | go build: OK | contractcheck: 0 findings";
}

// The Go files that a tool call changed: the path of an edit or a write, or each file header of a patch (#1407).
export function goFiles(event: ToolEvent, directory: string): string[] {
  const paths =
    event.tool === "patch"
      ? [...String(event.input?.patchText ?? "").matchAll(/^\*\*\* (?:Add|Update|Delete) File: (.+)$|^\*\*\* Move to: (.+)$/gm)].map(
          (match) => (match[1] ?? match[2]).trim(),
        )
      : event.tool === "edit" || event.tool === "write"
        ? [String(event.input?.path ?? "")]
        : [];
  return paths
    .filter((file) => file.endsWith(".go"))
    .map((file) => (path.isAbsolute(file) ? path.relative(directory, file) : file));
}

export function append(event: ToolEvent, report: string): void {
  const result = event.result ?? {};
  const content: Content[] = Array.isArray(result.content)
    ? result.content
    : [{ type: "text", text: typeof result.content === "string" ? result.content : (result.output ?? "") }];
  event.result = { ...result, content: [...content, { type: "text", text: `\n[harness post-edit check]\n${report}` }] };
}

// One line for each after-edit check, for the visualization (#1415), in the format both ways share. The loop names the
// folder in HARNESS_EVENTS_DIR. Nothing here reaches the model, and a failed write changes nothing.
export async function record(tool: string, files: string[], steps: Step[], report: string): Promise<void> {
  const folder = process.env.HARNESS_EVENTS_DIR;
  if (!folder) return;
  const rules = [...new Set([...report.matchAll(/\[([RB]\d{2})\]/g)].map((match) => match[1]))];
  const line = { ts_ms: Date.now(), tool, files, steps, ok: steps.every((step) => step.ok), rules, lines: report.split("\n").length };
  await appendFile(path.join(folder, "hook-events.ndjson"), JSON.stringify(line) + "\n").catch(() => undefined);
}

export default {
  id: "way-b-plus.check-after-edit",
  async setup(context: Context) {
    const directory = context.location.directory;
    await context.tool.hook("execute.after", async (event) => {
      if (event.status !== "completed") return;
      const files = goFiles(event, directory);
      if (files.length === 0) return;
      const steps: Step[] = [];
      const report = await checkContracts(directory, files, steps);
      append(event, report);
      await record(event.tool, files, steps, report);
    });
  },
};
