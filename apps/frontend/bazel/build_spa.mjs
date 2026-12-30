// Production bundle through Vite's programmatic API — the same `vite build`
// the package.json script runs.
//
// Vite/rolldown derive emitted asset names relative to the project root and
// reject escaping paths; the runfiles tree reaches sources through symlinks
// whose realpaths do not share the root prefix, so the project files are
// copied (dereferenced) into TEST_TMPDIR first. The rules_js-linked
// node_modules stays put and is reachable from the copy via a symlink.
import { build } from "vite";
import { cpSync, mkdirSync, rmSync, symlinkSync } from "node:fs";
import { resolve } from "node:path";

const work = `${process.env.TEST_TMPDIR}/spa`;
rmSync(work, { recursive: true, force: true });
mkdirSync(work, { recursive: true });
for (const item of ["src", "index.html", "vite.config.ts", "tsconfig.json", "package.json"]) {
  cpSync(item, `${work}/${item}`, { recursive: true, dereference: true });
}
symlinkSync(resolve("node_modules"), `${work}/node_modules`, "dir");

process.chdir(work);
await build();