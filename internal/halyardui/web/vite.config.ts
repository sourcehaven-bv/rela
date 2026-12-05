/// <reference types="vitest/config" />
import vue from "@vitejs/plugin-vue";
import { defineConfig, type Plugin } from "vite";

// The dev server proxies the Halyard API to a running rela-halyard. The proxy
// keeps the browser's Origin, so start rela-halyard with
// `-allowed-origin http://localhost:5176`.
const target = process.env["RELA_HALYARD_URL"] || "http://localhost:8080";

// Emits dist/.gitkeep: git tracks it so that the Go embed of dist/ compiles
// before the first build, and emptyOutDir would delete it otherwise.
function keepDist(): Plugin {
  return {
    name: "keep-dist",
    apply: "build",
    generateBundle() {
      this.emitFile({ type: "asset", fileName: ".gitkeep", source: "" });
    },
  };
}

export default defineConfig({
  root: import.meta.dirname,
  base: "/",
  plugins: [vue(), keepDist()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsDir: "assets",
  },
  server: {
    port: 5176,
    proxy: { "/api/halyard": { target } },
  },
  test: {
    environment: "node",
    include: ["src/**/*.test.ts"],
  },
});
