import { fileURLToPath } from "node:url";
import { mergeConfig, defineConfig } from "vitest/config";
import viteConfig from "./vite.config.ts";

export default mergeConfig(
  viteConfig,
  defineConfig({
    resolve: {
      alias: {
        dompurify: fileURLToPath(
          new URL("./test_stubs/dompurify.ts", import.meta.url),
        ),
      },
    },
    test: {
      include: ["src/**/*.test.ts"],
      environment: "node",
    },
  }),
);
