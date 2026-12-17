import type { NextConfig } from 'next';

// The Go hub is the only backend. /api/v1/* and /healthz are proxied here so
// the browser sees a single origin. Agents never use this proxy.
const hubUrl = process.env.GBACKUP_HUB_URL ?? 'https://127.0.0.1:8443';

const nextConfig: NextConfig = {
  poweredByHeader: false,
  reactStrictMode: true,
  async rewrites() {
    return [
      { source: '/api/v1/:path*', destination: `${hubUrl}/api/v1/:path*` },
    ];
  },
  async headers() {
    return [
      {
        source: '/:path*',
        headers: [
          { key: 'X-Frame-Options', value: 'DENY' },
          { key: 'X-Content-Type-Options', value: 'nosniff' },
          { key: 'Referrer-Policy', value: 'same-origin' },
        ],
      },
    ];
  },
};

export default nextConfig;
