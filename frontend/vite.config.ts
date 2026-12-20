import { defineConfig, type Plugin } from "vite";
import { qwikVite } from "@builder.io/qwik/optimizer";

const backend = process.env.BACKEND_URL ?? "http://localhost:8080";

// The client-only app imports the Qwik event loader for its side effects, but
// Qwik's package.json says "sideEffects": false, so the production build drops
// the import and no click, submit or change handler ever runs. This keeps it.
const keepQwikloader: Plugin = {
  name: "keep-qwikloader",
  enforce: "pre",
  async resolveId(source, importer, options) {
    if (!source.endsWith("qwikloader.js")) return null;
    const resolved = await this.resolve(source, importer, { ...options, skipSelf: true });
    return resolved && { ...resolved, moduleSideEffects: true };
  },
};

export default defineConfig({
  plugins: [keepQwikloader, qwikVite({ csr: true })],
  server: { port: 5173, proxy: { "/api": backend } },
  preview: { proxy: { "/api": backend } },
});
