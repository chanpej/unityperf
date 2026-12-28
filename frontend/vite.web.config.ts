import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const local = (path: string) => fileURLToPath(new URL(path, import.meta.url));

// 网页版：同一套界面，@wailsio/runtime 换成浏览器实现。用 build/web/build.mjs 构建。
export default defineConfig({
  base: "./", // 可以部署在网站的任意子目录。
  define: { "import.meta.env.VITE_UNITYPERF_WEB": JSON.stringify("1") },
  resolve: { alias: { "@wailsio/runtime": local("./src/web/runtime.ts") } },
  build: { outDir: local("../bin/web"), emptyOutDir: true, chunkSizeWarningLimit: 1000 },
  worker: { format: "es" },
  server: { host: "127.0.0.1", port: 9246, strictPort: true },
  plugins: [
    react(),
    {
      name: "unityperf-web-entry",
      transformIndexHtml: { order: "pre", handler: (html) => html.replace("/src/main.tsx", "/src/web/main.tsx") },
    },
  ],
});
