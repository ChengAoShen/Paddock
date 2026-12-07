import { defineConfig } from "vite";
import preact from "@preact/preset-vite";
import { cpSync, readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

const pkg = JSON.parse(readFileSync(new URL("./package.json", import.meta.url), "utf8"));
// PAGES_VERSION overrides package.json's version, to publish a bundle.
const version = process.env.PAGES_VERSION || pkg.version;
const outDir = process.env.PAGES_OUT || resolve(import.meta.dirname, "../bundle/dist");

export default defineConfig({
  base: "./",
  plugins: [
    preact(),
    {
      // The shell reads the bundle's version from version.json; .gitkeep
      // keeps the embed directory in git.
      name: "paddock-version",
      closeBundle() {
        writeFileSync(resolve(outDir, "version.json"), JSON.stringify({ version }) + "\n");
        // pdf.js draws the 14 standard PDF fonts from these files.
        cpSync(resolve(import.meta.dirname, "node_modules/pdfjs-dist/standard_fonts"), resolve(outDir, "pdfjs/standard_fonts"), { recursive: true });
        if (!process.env.PAGES_OUT) writeFileSync(resolve(outDir, ".gitkeep"), "");
      },
    },
  ],
  define: {
    __PAGES_VERSION__: JSON.stringify(version),
    __PAGES_BROKEN__: JSON.stringify(process.env.PAGES_BROKEN === "1"),
  },
  build: {
    outDir,
    emptyOutDir: true,
    target: "es2022",
    chunkSizeWarningLimit: 1500,
  },
});
