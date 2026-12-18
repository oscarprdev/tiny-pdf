import { defineConfig } from "vite";
import { qwikVite } from "@builder.io/qwik/optimizer";

const backend = process.env.BACKEND_URL ?? "http://localhost:8080";

export default defineConfig({
  plugins: [qwikVite({ csr: true })],
  server: { port: 5173, proxy: { "/api": backend } },
  preview: { proxy: { "/api": backend } },
});
