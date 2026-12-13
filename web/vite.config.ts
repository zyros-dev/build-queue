import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The dev server forwards API calls to a locally running `bq server`.
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": process.env.BQ_SERVER ?? "http://127.0.0.1:8743" } },
  build: { outDir: "dist", emptyOutDir: false },
});
