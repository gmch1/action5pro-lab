// Only the development machine needs Node. The camera serves the static export.
export default {
  output: "export",
  devIndicators: false,
  poweredByHeader: false,
  images: { unoptimized: true },
  reactStrictMode: true,
  experimental: { cpus: 2 },
  generateBuildId: async () => "action5",
};
