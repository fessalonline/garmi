// garmi tsmap helper: drives the TypeScript 7.1 snapshot API (typescript/sync)
// for pkg/tsmap. It runs as a separate process and speaks JSON lines on
// stdin/stdout: {"id":1,"method":"check","params":{...}} -> {"id":1,"result":...}.
// Virtual files (.gox.ts) are served to the compiler through the API's host
// filesystem callbacks; everything else falls through to the OS.
import { createRequire } from "node:module";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { createInterface } from "node:readline";

const [tsDir, cwd, tsgo] = process.argv.slice(process.argv.length - 3);
const req = createRequire(join(tsDir, "..", "..", "__garmi_tsmap__.js"));
const { API } = await import(pathToFileURL(req.resolve("typescript/sync")).href);
const { serverFS } = await import(pathToFileURL(req.resolve("typescript/fs")).href);
const tsVersion = req("typescript/package.json").version;

const virt = new Map();
const api = new API({
  cwd,
  tsserverPath: tsgo || undefined,
  fs: {
    readFile: (f) => (virt.has(f) ? virt.get(f) : serverFS.useOS),
    fileExists: (f) => (virt.has(f) ? true : serverFS.useOS),
    directoryExists: serverFS.useOS,
    getAccessibleEntries: serverFS.useOS,
    realpath: serverFS.useOS,
    stat: serverFS.useOS,
    writeFile: serverFS.noop,
    removeFile: serverFS.noop,
  },
});

let snapshot = null;
let programKey = "";

function flatten(d) {
  if (typeof d.text === "string") return d.text;
  if (typeof d.messageText === "string") return d.messageText;
  return JSON.stringify(d.text ?? d.messageText ?? "");
}

function diag(d) {
  return {
    file: d.fileName ?? "",
    pos: d.pos ?? 0,
    end: d.end ?? 0,
    line: d.startPosition?.line ?? 0,
    character: d.startPosition?.character ?? 0,
    code: d.code ?? 0,
    category: d.category ?? 1,
    text: flatten(d),
  };
}

function project(roots, options, changed) {
  const key = JSON.stringify([roots, options]);
  if (snapshot === null || key !== programKey) {
    snapshot?.dispose();
    snapshot = api.createSnapshot({ createPrograms: [{ rootFiles: roots, compilerOptions: options }] });
    programKey = key;
  } else if (changed.length > 0) {
    const next = snapshot.update({ fileNotifications: { changed }, ensurePrograms: true });
    snapshot.dispose();
    snapshot = next;
  }
  return snapshot.getProjects()[0];
}

const methods = {
  version: () => ({ typescript: tsVersion }),
  // check: set virtual files, (re)build the snapshot incrementally and return
  // syntactic + semantic diagnostics of the root files.
  check({ files = [], roots, options }) {
    const changed = [];
    for (const f of files) {
      if (virt.get(f.path) !== f.content) {
        virt.set(f.path, f.content);
        changed.push(f.path);
      }
    }
    const p = project(roots, options, changed);
    const out = [];
    for (const d of p.program.getSyntacticDiagnostics(roots)) out.push(diag(d));
    if (out.length === 0) for (const d of p.program.getSemanticDiagnostics(roots)) out.push(diag(d));
    for (const d of p.program.getProgramDiagnostics()) out.push(diag(d));
    return { diagnostics: out };
  },
  // typeAt: the type at a UTF-16 offset of a file in the current snapshot.
  typeAt({ path, position }) {
    if (snapshot === null) throw new Error("typeAt before check");
    const p = snapshot.getProjects()[0];
    const t = p.checker.getTypeAtPosition(path, position);
    return { type: t ? p.checker.typeToString(t) : "" };
  },
  transpile({ source, fileName, options }) {
    const r = api.transpileModule(source, { fileName, compilerOptions: options, reportDiagnostics: true });
    return { output: r.outputText, diagnostics: (r.diagnostics ?? []).map(diag) };
  },
};

const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });
for await (const line of rl) {
  if (!line.trim()) continue;
  let msg;
  try {
    msg = JSON.parse(line);
    const fn = methods[msg.method];
    if (!fn) throw new Error(`unknown method ${msg.method}`);
    process.stdout.write(JSON.stringify({ id: msg.id, result: fn(msg.params ?? {}) }) + "\n");
  } catch (e) {
    process.stdout.write(JSON.stringify({ id: msg?.id ?? 0, error: String(e?.stack ?? e) }) + "\n");
  }
}
snapshot?.dispose();
api.close();
