// Regenerates the typed API client from contract/openapi.yaml (genrule copy of
// the repo-root spec) and fails when it
// differs from the committed src/api/schema.d.ts (the Bazel replacement for
// the old `gen:api && git diff` CI step). The js_test's chdir puts the cwd at
// apps/frontend; scratch output goes to TEST_TMPDIR.
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const cli = fileURLToPath(
  new URL("../node_modules/openapi-typescript/bin/cli.js", import.meta.url),
);
const out = `${process.env.TEST_TMPDIR}/schema.d.ts`;

// Unpack the contract tarball produced by the contract_files genrule so the
// spec (and its .spectral.yaml ruleset) sit where the tools expect them.
const unpack = spawnSync("tar", ["-xf", "contract-files.tar", "-C", "."], { stdio: "inherit" });
if (unpack.status !== 0) process.exit(unpack.status ?? 1);

const gen = spawnSync(process.execPath, [cli, "contract/openapi.yaml", "-o", out], {
  stdio: "inherit",
});
if (gen.status !== 0) process.exit(gen.status ?? 1);

const committed = readFileSync("src/api/schema.d.ts", "utf8");
const generated = readFileSync(out, "utf8");
if (committed !== generated) {
  console.error(
    "src/api/schema.d.ts is stale; run 'pnpm run gen:api' in apps/frontend/ and commit the result.",
  );
  process.exit(1);
}