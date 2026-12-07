import path from "node:path";
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [tailwindcss(), svelte()],
  resolve: {
    alias: { $lib: path.resolve("./src/lib") },
  },
  build: {
    // web/embed.go embeds dist/; ui/ is the part Vite owns and empties.
    outDir: "dist/ui",
    emptyOutDir: true,
  },
  server: {
    // `pnpm run dev` talks to a locally running acoustic-bot.
    proxy: { "/api": { target: "http://localhost:8080", ws: true } },
  },
});
