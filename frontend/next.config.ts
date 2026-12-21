import type { NextConfig } from "next";

// `next build` writes a static site to out/, which the Go backend serves next
// to /api (the token lives in localStorage, so every page is client-rendered
// anyway). `next dev` forwards /api to the backend instead, which a static
// export does not allow.
const production = process.env.NODE_ENV === "production";

const nextConfig: NextConfig = {
  ...(production
    ? { output: "export" as const }
    : {
        async rewrites() {
          return [{ source: "/api/:path*", destination: "http://localhost:8080/api/:path*" }];
        },
      }),
  turbopack: {
    rules: {
      "*.css": { loaders: ["@tailwindcss/turbopack"] },
    },
  },
};

export default nextConfig;
