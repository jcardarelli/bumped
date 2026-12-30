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
    // Exercises the generated client end-to-end through the dev proxy:
    // sends Accept: application/json and parses the Restaurant array.
    client
      .GET("/api/v1/restaurants")
      .then(({ response, data }) => {
        if (!response.ok || !Array.isArray(data)) {
          setStatus(`list → ${response.status}`);
          return;
        }
        const names = data.map((r) => r.name).join(", ");
        setStatus(`list → ${response.status} (${data.length} restaurants${names ? `: ${names}` : ""})`);
      })
      .catch((err) => setStatus(String(err)));
  }, []);

  return <code>{status}</code>;
}
