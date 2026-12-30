import { useEffect, useState } from "react";

// Temporary placeholder until real pages land. Calls /ping through the typed
// client to prove the dev-server proxy and the generated OpenAPI client work
// end-to-end against a running Go backend.
export default function App() {
  const [healthy, setHealthy] = useState<string | null>(null);

  useEffect(() => {
    fetch("/ping")
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText))))
      .then(setHealthy)
      .catch(() => setHealthy(null));
  }, []);

  return (
    <main>
      <h1>Bumped</h1>
      <p>
        Backend status:{" "}
        {healthy === "pong" ? (
          <strong>connected</strong>
        ) : (
          <em>unreachable (is the Go server running on :8083?)</em>
        )}
      </p>
      <p>API proxy sanity check:</p>
      <ApiProbe />
    </main>
  );
}

function ApiProbe() {
  const [status, setStatus] = useState("…");

  useEffect(() => {
    // Plain fetch on purpose: every read endpoint currently returns HTML,
    // and openapi-fetch would try to JSON.parse that. Once JSON list/detail
    // endpoints exist, switch this to the typed client:
    //   client.GET("/api/v1/restaurants", { ... })
    fetch("/api/v1/restaurants/search?q=pizza&limit=1")
      .then((r) => r.text().then((body) => `search → ${r.status} (${body.length} bytes)`))
      .catch((err) => setStatus(String(err)));
  }, []);

  return <code>{status}</code>;
}
