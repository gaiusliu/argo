import { defineConfig } from "vite";

const target = process.env.ARGO_WEB_API_TARGET ?? "http://127.0.0.1:4090";

export default defineConfig({
  server: {
    host: "127.0.0.1",
    proxy: { "/prompt": target, "/voyage/": target },
  },
});
