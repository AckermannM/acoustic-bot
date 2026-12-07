import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

export default defineConfig({
  plugins: [svelte()],
  build: {
    // web/embed.go embeds dist/; ui/ is the part Vite owns and empties.
    outDir: "dist/ui",
    emptyOutDir: true,
  },
  server: {
    // `pnpm run dev` talks to a locally running acoustic-bot.
    proxy: { "/api": "http://localhost:8080" },
  },
});
