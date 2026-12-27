// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { execSync } from "node:child_process";
import { fileURLToPath } from "node:url";

// Dev-channel stamp: 0.0.0-dev-<short-sha>. Release images bake the bare
// SemVer via VITE_APP_VERSION instead; local dev falls back to the git hash.
function devStamp(): string {
  try {
    return `0.0.0-dev-${execSync("git rev-parse --short HEAD", { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim()}`;
  } catch {
    return "0.0.0-dev";
  }
}

export default defineConfig({
  define: {
    "import.meta.env.VITE_APP_VERSION": JSON.stringify(
      process.env.VITE_APP_VERSION ?? devStamp(),
    ),
  },
  plugins: [react()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    host: "0.0.0.0",
    port: 5173,
    proxy: {
      // Preserve Host so backend Origin checks see the browser's same origin.
      "/v1": {
        target: "http://127.0.0.1:8090",
      },
      "/healthz": {
        target: "http://127.0.0.1:8090",
      },
      // NS ticket callback returns to the backend; the SPA login page at
      // /auth/login stays on the frontend route.
      "^/auth/(?!login(?:$|[/?#]))": {
        target: "http://127.0.0.1:8090",
      },
      "/api/docs": {
        target: "http://127.0.0.1:8090",
      },
    },
  },
});
