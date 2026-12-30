import { useEffect, useState } from "react";
import { client } from "./api/client";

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
      <p>Typed API client sanity check:</p>
      <ApiProbe />
    </main>
  );
}

function ApiProbe() {
  const [status, setStatus] = useState("…");

  useEffect(() => {
    // Any call through the typed client validates the generated schema at
    // compile time; runtime errors just mean the endpoint needs auth/data.
    client.GET("/api/v1/restaurants/search", {
      params: { query: { q: "restaurant", limit: 1 } },
    })
      .then(({ response }) => setStatus(`search → ${response.status}`))
      .catch((err) => setStatus(String(err)));
  }, []);

  return <code>{status}</code>;
}
