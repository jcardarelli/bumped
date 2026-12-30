import createClient from "openapi-fetch";
import type { paths } from "./schema";

// Typed OpenAPI client: every request/response is checked against
// openapi.yaml (regenerate with `pnpm run gen:api`). Base URL is relative so
// the Vite dev proxy and any future same-origin embed both work unchanged.
//
// The default Accept header selects the JSON representation on routes that
// serve both HTML and JSON (list/detail); without it the server answers
// with HTML pages meant for browsers.
export const client = createClient<paths>({
  headers: { Accept: "application/json" },
});
