import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Dev server proxies API calls to the Go backend on :8083 so no CORS config
// is needed. Production builds are embedded into the Go binary instead.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: {
      "/api": "http://localhost:8083",
      "/ping": "http://localhost:8083",
    },
  },
  build: {
    // Build straight into the embed location consumed by go:embed once the
    // server-side embedding route lands (see docs). Kept here so local builds
    // match production output.
    outDir: "dist",
    emptyOutDir: true,
  },
});
