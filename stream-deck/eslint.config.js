// ESLint for the Stream Deck plugin: JavaScript and TypeScript recommended
// rules. Type checking itself is tsc's job (`pnpm run check`).
import js from "@eslint/js";
import globals from "globals";
import ts from "typescript-eslint";

export default ts.config(
  { ignores: ["dist/", "node_modules/", "*.sdPlugin/bin/", "*.sdPlugin/ui/*.js"] },
  js.configs.recommended,
  ...ts.configs.recommended,
  {
    languageOptions: { globals: { ...globals.node } },
  },
  {
    // The property inspector runs in the Stream Deck app's browser view.
    files: ["src/inspector/**/*.ts"],
    languageOptions: { globals: { ...globals.browser } },
  },
);
