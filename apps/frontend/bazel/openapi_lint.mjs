// Lints contract/openapi.yaml (genrule unpack of the repo-root spec) with Spectral (pinned devDependency), replacing
// the old openapi.yml workflow step. The js_test's chdir puts the cwd at
// apps/frontend; the contract/ dir carries openapi.yaml plus its .spectral.yaml
// ruleset (copied there by the contract_files genrule), which Spectral discovers
// next to the linted file.
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const spectral = fileURLToPath(
  new URL("../node_modules/@stoplight/spectral-cli/dist/index.js", import.meta.url),
);
// Unpack the contract tarball produced by the contract_files genrule so the
// spec (and its .spectral.yaml ruleset) sit where the tools expect them.
const unpack = spawnSync("tar", ["-xf", "contract-files.tar", "-C", "."], { stdio: "inherit" });
if (unpack.status !== 0) process.exit(unpack.status ?? 1);

const result = spawnSync(
  process.execPath,
  [
    spectral,
    "lint",
    "contract/openapi.yaml",
    "--ruleset",
    "contract/.spectral.yaml",
    "--fail-severity",
    "warn",
  ],
  { stdio: "inherit" },
);
process.exit(result.status ?? 1);