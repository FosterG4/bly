import type { Metadata } from 'next';
import { headers } from 'next/headers';
import { Familjen_Grotesk, Archivo, IBM_Plex_Mono } from 'next/font/google';
import { Providers } from '@/components/providers';
import './globals.css';

// Display: Familjen Grotesk (titles, figures, brand). Body: Archivo.
// Mono: IBM Plex Mono for the register voice (timestamps, labels, data).
const display = Familjen_Grotesk({
  subsets: ['latin'],
  display: 'swap',
  variable: '--font-familjen',
});
const body = Archivo({
  subsets: ['latin'],
  display: 'swap',
  variable: '--font-archivo',
});
const mono = IBM_Plex_Mono({
  subsets: ['latin'],
  weight: ['400', '500', '600'],
  display: 'swap',
  variable: '--font-plex-mono',
});

export const metadata: Metadata = {
  title: 'GBackup — Backuply Fleet Register',
  description: 'One register for every Backuply server: desired jobs, observed state, signed actions.',
};

// Nonce-based CSP (src/proxy.ts) requires every page to be rendered per
// request so the nonce can be applied to framework and page scripts.
export const dynamic = 'force-dynamic';

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const nonce = (await headers()).get('x-nonce') ?? undefined;
  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={`${display.variable} ${body.variable} ${mono.variable}`}
    >
      <body>
        <Providers nonce={nonce}>{children}</Providers>
      </body>
    </html>
  );
}
