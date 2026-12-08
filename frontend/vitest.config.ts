import path from "path"

import { loadEnv } from "vite"
import { defineConfig } from "vitest/config"

export default defineConfig({
  resolve: {
    alias: {
      // Mirrors tsconfig.json's "@/*" -> "./src/*" path mapping, so tests
      // can use the same import aliases as application code.
      "@": path.resolve(__dirname, "./src"),
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./vitest.setup.ts"],
    // Load .env into process.env for tests, mirroring how Next.js inlines
    // these vars at build time. The defaults come first so tests also pass
    // where no .env exists (CI); a local .env can still override them.
    env: { NEXT_PUBLIC_API_URL: "http://localhost:8080", ...loadEnv("test", process.cwd(), "") },
    coverage: {
      provider: "v8",
      // Logic and hooks only: the project does not render components in tests (CLAUDE.md).
      include: ["src/**/*.ts"],
      exclude: [
        "src/**/*.test.ts",
        "src/types/**",
        // Declarative wiring and static data with no branches to test.
        "src/proxy.ts",
        "src/app/robots.ts",
        "src/app/sitemap.ts",
        "src/i18n/**",
        "src/lib/countries.ts",
        "src/lib/countryCoordinates.ts",
        "src/lib/constants.ts",
      ],
      reporter: ["text-summary", "json-summary", "lcov"],
      thresholds: { statements: 95, branches: 95, functions: 95, lines: 95 },
    },
  },
})
