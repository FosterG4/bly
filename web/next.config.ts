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
    const security = [
      { key: 'X-Frame-Options', value: 'DENY' },
      { key: 'X-Content-Type-Options', value: 'nosniff' },
      { key: 'Referrer-Policy', value: 'same-origin' },
    ];
    return [
      {
        // Immutable hashed assets keep long-lived caching.
        source: '/_next/static/:path*',
        headers: [{ key: 'Cache-Control', value: 'public, max-age=31536000, immutable' }],
      },
      {
        // Everything else (pages, RSC payloads, API responses) must never be
        // served from a stale browser cache: after a deploy the dashboard must
        // show the new build immediately.
        source: '/((?!_next/static/|_next/image).*)',
        headers: [...security, { key: 'Cache-Control', value: 'no-store, must-revalidate' }],
      },
    ];
  },
};

export default nextConfig;
