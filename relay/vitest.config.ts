import { cloudflareTest } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [
    cloudflareTest({
      wrangler: { configPath: "./wrangler.toml" },
      miniflare: {
        bindings: {
          // Small limits so the tests can reach them.
          MAX_DEVICES: "3",
          BUFFER_MAX_FRAMES: "4",
          RATE_FRAMES_PER_SECOND: "50",
          PUSH_PER_10_MIN: "3",
          ROOM_DAILY_MESSAGES: "20",
          ADMIN_TOKEN: "test-admin",
        },
      },
    }),
  ],
});
