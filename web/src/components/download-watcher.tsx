'use client';

import * as React from 'react';
import { toast } from 'sonner';
import { api } from '@/lib/api';

// Background download watcher: downloads are prepared by the agent without
// blocking the page. The pending list lives in localStorage so the user can
// navigate away (or reload) and still get a notification with a Download
// button when the archive is ready on the hub.

export type PendingDownload = {
  id: string;
  serverId: string;
  serverName?: string;
  filename: string;
};

const STORAGE_KEY = 'gbackup.pendingDownloads';
const EVENT = 'gbackup:pending-downloads-changed';

export function readPendingDownloads(): PendingDownload[] {
  if (typeof window === 'undefined') return [];
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return [];
    const list = JSON.parse(raw);
    if (!Array.isArray(list)) return [];
    return list.filter((x) => x && typeof x.id === 'string' && typeof x.serverId === 'string' && typeof x.filename === 'string');
  } catch {
    return [];
  }
}

function writePendingDownloads(list: PendingDownload[]) {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(list));
  } catch {
    /* ignore quota/privacy errors */
  }
  window.dispatchEvent(new Event(EVENT));
}

export function queuePendingDownload(item: PendingDownload) {
  const list = readPendingDownloads().filter((x) => x.id !== item.id);
  list.push(item);
  writePendingDownloads(list);
}

function triggerBrowserDownload(commandId: string, filename: string) {
  const a = document.createElement('a');
  a.href = `/api/v1/downloads/${commandId}`;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
}

const TERMINAL = new Set(['succeeded', 'failed', 'rejected', 'cancelled', 'expired']);

export function DownloadWatcher() {
  React.useEffect(() => {
    let stopped = false;
    let busy = false;

    const tick = async () => {
      if (busy || stopped) return;
      const pending = readPendingDownloads();
      if (pending.length === 0) return;
      busy = true;
      try {
        const byServer = new Map<string, PendingDownload[]>();
        for (const p of pending) {
          const arr = byServer.get(p.serverId) ?? [];
          arr.push(p);
          byServer.set(p.serverId, arr);
        }
        const finished: PendingDownload[] = [];
        for (const [serverId, items] of byServer) {
          if (stopped) return;
          let cmds;
          try {
            cmds = (await api.commands(serverId)).commands;
          } catch {
            continue; // transient network/auth error: retry next tick
          }
          for (const it of items) {
            const c = cmds.find((x) => x.id === it.id);
            if (!c || !TERMINAL.has(c.status)) continue;
            finished.push(it);
            if (c.status === 'succeeded') {
              toast.success(`Backup ready: ${it.filename}`, {
                description: it.serverName ? `From ${it.serverName}. Your download is ready.` : 'Your download is ready.',
                duration: 20000,
                action: { label: 'Download', onClick: () => triggerBrowserDownload(it.id, it.filename) },
              });
            } else if (c.status === 'failed' || c.status === 'rejected') {
              toast.error(`Download ${c.status}: ${it.filename}`, {
                description: c.error ? c.error.slice(0, 240) : undefined,
                duration: 12000,
              });
            } else {
              toast.error(`Download ${c.status}: ${it.filename}`, { duration: 10000 });
            }
          }
        }
        if (finished.length > 0) {
          const done = new Set(finished.map((x) => x.id));
          writePendingDownloads(readPendingDownloads().filter((x) => !done.has(x.id)));
        }
      } finally {
        busy = false;
      }
    };

    const kick = () => {
      void tick();
    };

    kick();
    const iv = window.setInterval(kick, 4000);
    window.addEventListener(EVENT, kick);
    window.addEventListener('focus', kick);
    return () => {
      stopped = true;
      window.clearInterval(iv);
      window.removeEventListener(EVENT, kick);
      window.removeEventListener('focus', kick);
    };
  }, []);

  return null;
}
