// Runs tsc --noEmit exactly like `pnpm run typecheck`. Consumed by the
// //apps/frontend:typecheck js_test; its chdir puts the cwd at
// apps/frontend, where tsconfig.json and src/ live.
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const tsc = fileURLToPath(new URL("../node_modules/typescript/bin/tsc", import.meta.url));
const result = spawnSync(process.execPath, [tsc, "--noEmit"], { stdio: "inherit" });
process.exit(result.status ?? 1);