import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, loadEnv } from "vite"

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, path.resolve(import.meta.dirname, ".."), "API_URL")
  const target = env.API_URL || "http://127.0.0.1:8080"
  return {
    plugins: [react(), tailwindcss()],
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
    server: {
      port: 3800,
      strictPort: true,
      proxy: {
        // Preserve the browser's Host and cookies for session and origin checks.
        "/api": { target },
        "/auth": { target },
      },
    },
  }
})
