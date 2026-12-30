import createClient from "openapi-fetch";
import type { paths } from "./schema";

// Typed OpenAPI client: every request/response is checked against
// openapi.yaml (regenerate with `npm run gen:api`). Base URL is relative so
// the Vite dev proxy and any future same-origin embed both work unchanged.
export const client = createClient<paths>();
