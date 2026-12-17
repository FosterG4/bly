// VPS deployment E2E driver (dashboard reached through SSH tunnel on :3000).
import { chromium } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';

const BASE = process.env.E2E_BASE || 'http://localhost:3000';
const SCRATCH = process.env.E2E_SCRATCH;
const SHOTS = path.join(SCRATCH, 'gbackup-vps-shots');
const STATE = path.join(SCRATCH, 'gbackup-vps-state.json');
fs.mkdirSync(SHOTS, { recursive: true });
const ADMIN = { user: process.env.E2E_USER || 'admin', pass: process.env.E2E_PASS };
const CLIENT = 'Acme Hosting';
const GROUP = 'Production';
const SERVER = 'whm-gdev';
const phase = process.argv[2] || 'setup';
const log = (...a) => console.log('[vps]', ...a);
const state = fs.existsSync(STATE) ? JSON.parse(fs.readFileSync(STATE, 'utf8')) : {};
const saveState = () => fs.writeFileSync(STATE, JSON.stringify(state, null, 2));

if (!ADMIN.pass) throw new Error('E2E_PASS is required');

const browser = await chromium.launch({ headless: true });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, acceptDownloads: true });
const page = await ctx.newPage();
page.setDefaultTimeout(15000);

async function login() {
  await page.goto(`${BASE}/login`);
  await page.getByLabel('Username').fill(ADMIN.user);
  await page.getByLabel('Password').fill(ADMIN.pass);
  await page.getByRole('button', { name: /sign in/i }).click();
  await page.waitForURL((u) => new URL(u).pathname === '/', { timeout: 15000 });
  await page.getByRole('heading', { name: 'Overview' }).waitFor({ timeout: 15000 });
  log('logged in to', BASE);
}

try {
  if (phase === 'setup') {
    await login();
    await page.goto(`${BASE}/clients`);
    await page.getByRole('button', { name: /new client|add client|create client/i }).first().click();
    let d = page.getByRole('dialog');
    await d.getByLabel(/^name/i).first().fill(CLIENT);
    await d.getByRole('button', { name: /create|save|add/i }).click();
    await page.getByText(CLIENT).first().waitFor();
    await page.getByRole('button', { name: /new group|add group|create group/i }).first().click();
    d = page.getByRole('dialog');
    await d.getByLabel(/client/i).selectOption({ label: CLIENT });
    await d.getByLabel(/^(name|group name)/i).fill(GROUP);
    await d.getByRole('button', { name: /create|save|add/i }).click();
    await page.getByText(GROUP).first().waitFor();
    await page.goto(`${BASE}/servers`);
    await page.getByRole('button', { name: /add server|new server|register server/i }).first().click();
    d = page.getByRole('dialog');
    await d.getByLabel(/client/i).selectOption({ label: CLIENT });
    await d.getByLabel(/group/i).selectOption({ label: GROUP });
    await d.getByLabel(/^server name|^name/i).fill(SERVER);
    await d.getByLabel(/hostname/i).fill('hub.gdev.site');
    await d.getByRole('button', { name: /register|create|save/i }).click();
    await page.getByRole('link', { name: SERVER }).waitFor();
    await page.getByRole('link', { name: SERVER }).click();
    await page.waitForURL(/\/servers\/[0-9a-f-]+$/);
    state.serverId = new URL(page.url()).pathname.split('/').pop();
    await page.getByRole('button', { name: /issue bundle/i }).first().click();
    d = page.getByRole('dialog');
    await d.getByRole('button', { name: /issue bundle/i }).click();
    await d.getByText(/Bundle for/i).waitFor();
    const [dl] = await Promise.all([page.waitForEvent('download'), d.getByRole('button', { name: /download bundle/i }).click()]);
    state.bundlePath = path.join(SCRATCH, 'gbackup-vps-bundle.json');
    await dl.saveAs(state.bundlePath);
    const b = JSON.parse(fs.readFileSync(state.bundlePath, 'utf8'));
    log('bundle downloaded; hub_url=', b.hub_url, 'server_id=', b.server_id);
    await d.getByRole('button', { name: 'Done' }).click();
    await page.screenshot({ path: path.join(SHOTS, '01-server-pending.png'), fullPage: true });
    saveState();
    log('SETUP DONE serverId=' + state.serverId);
  } else if (phase === 'inventory') {
    await login();
    const inv = await page.evaluate(async (sid) => {
      const j = await (await fetch(`/api/v1/servers/${sid}`)).json();
      const s = j.server || {};
      return {
        accounts: s.accounts,
        destinations: s.destinations,
        restore_points_count: (s.restore_points ?? []).length,
        first_restore_points: (s.restore_points ?? []).slice(0, 3),
        last_restore_points: (s.restore_points ?? []).slice(-2),
        warnings: s.warnings,
      };
    }, state.serverId);
    log('INVENTORY', JSON.stringify(inv));
    await page.goto(`${BASE}/servers/${state.serverId}`);
    await page.getByRole('heading', { name: SERVER }).waitFor();
    await page.getByRole('tab', { name: /inventory/i }).click();
    await page.getByRole('heading', { name: 'Restore points' }).waitFor();
    await page.waitForTimeout(400);
    const shot = path.join(SHOTS, '03-inventory-tab.png');
    await page.screenshot({ path: shot, fullPage: true });
    log('screenshot', shot);
  } else if (phase === 'status') {
    await login();
    const snap = await page.evaluate(async () => {
      const s = await (await fetch('/api/v1/servers')).json();
      const a = await (await fetch('/api/v1/alerts')).json();
      const srv = (s.servers ?? [])[0] || {};
      return {
        server: { name: srv.name, status: srv.status, heartbeat_healthy: srv.heartbeat_healthy, heartbeat_age_sec: srv.heartbeat_age_sec, backuply: srv.backuply_version },
        alerts: (a.alerts ?? []).map((x) => ({ kind: x.kind, message: x.message })),
      };
    });
    log('STATUS', JSON.stringify(snap));
    const name = process.argv[3] || 'status';
    await page.waitForTimeout(500);
    await page.screenshot({ path: path.join(SHOTS, `${name}-overview.png`), fullPage: true });
  } else {
    throw new Error('unknown phase ' + phase);
  }
} finally {
  await browser.close();
}
