import eslint from "@eslint/js";
import { defineConfig } from "eslint/config";
import eslintConfigPrettier from "eslint-config-prettier/flat";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

export default defineConfig(
  {
    ignores: [
      "**/coverage/**",
      "**/dist/**",
      "**/fixtures/**",
      "**/node_modules/**",
      "**/playwright-report/**",
      "**/test-results/**",
      "src/api/wire.generated.ts",
    ],
  },
  {
    files: ["**/*.{js,cjs,mjs}"],
    extends: [eslint.configs.recommended],
  },
  {
    files: ["**/*.{ts,tsx}"],
    extends: [eslint.configs.recommended, tseslint.configs.recommended],
    rules: {
      "@typescript-eslint/no-unused-vars": "off",
      "no-undef": "off",
      "no-unused-vars": "off",
    },
  },
  {
    files: ["src/api/context-sync.ts", "src/api/queries.ts"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          paths: [
            {
              name: "./subject-queries",
              message: "Import Subject hooks directly from their domain module in consumers.",
            },
          ],
          patterns: [
            {
              regex:
                "(?:^|/)(?:features|hooks|components|pages)(?:/|$)|(?:^|/)(?:bootstrap|app|admin-app|main|admin-main|portal-main)(?:\\.[cm]?[jt]sx?)?$",
              message: "Session transport and shared queries must not import application code.",
            },
          ],
        },
      ],
    },
  },
  {
    files: ["src/api/legal-knowledge.ts"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            {
              regex: "(?:^|/)governed-knowledge(?:\\.[cm]?[jt]sx?)?$",
              allowTypeImports: true,
              message:
                "Governed versions may use legal metadata. Keep the dependency in that direction.",
            },
          ],
        },
      ],
    },
  },
  reactHooks.configs.flat.recommended,
  {
    rules: {
      // Surface Compiler adoption diagnostics without requiring an unrelated
      // rewrite of existing pages. Core Hooks correctness rules stay enabled.
      "react-hooks/refs": "warn",
      "react-hooks/set-state-in-effect": "warn",
    },
  },
  eslintConfigPrettier,
);
