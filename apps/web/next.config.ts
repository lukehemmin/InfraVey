import type { NextConfig } from 'next';

const config: NextConfig = {
  output: 'standalone',
  poweredByHeader: false,
  async rewrites() {
    // Standalone serializes rewrites at build time. Keep this destination local
    // so the server handler can resolve the upstream from the runtime env.
    return { beforeFiles: [{ source: '/api/v1/:path*', destination: '/core-proxy/:path*' }] };
  },
};

export default config;
