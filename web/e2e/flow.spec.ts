import { test, expect, type Page } from '@playwright/test';
import { spawn, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';

const PASSWORD = process.env.GBACKUP_E2E_PASSWORD ?? 'e2e-password-123456';
const USERNAME = process.env.GBACKUP_E2E_USER ?? 'admin';
const AGENT_BIN = process.env.GBACKUP_AGENT_BIN;
const STAMP = Date.now().toString(36);
const CLIENT = `Flow Client ${STAMP}`;
const GROUP = `Flow Group ${STAMP}`;
const SERVER = `flow-${STAMP}`;
const TEMPLATE = `Flow Template ${STAMP}`;
const JOB = `flow-job-${STAMP}`;

async function login(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill(USERNAME);
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: /sign in/i }).click();
  await expect(page).toHaveURL(/\/$/);
}

// A long-running fake agent is needed because the fake adapter keeps its jobs
// in memory: a new `--once` process would lose the applied template.
let agentProc: ChildProcess | null = null;
function startAgent(bundlePath: string) {
  if (!AGENT_BIN || agentProc) return;
  agentProc = spawn(AGENT_BIN, ['--config', bundlePath], {
    env: { ...process.env, GBACKUP_AGENT_FAKE: '1' },
    stdio: 'ignore',
  });
}

test.describe('full dashboard flow', () => {
  test.describe.configure({ mode: 'serial' });
  let bundlePath = '';
  test.afterAll(() => {
    agentProc?.kill();
    agentProc = null;
  });

  test('create client, group and server', async ({ page }) => {
    await login(page);

    // Client
    await page.goto('/clients');
    await page.getByRole('button', { name: /new client|add client|create client/i }).first().click();
    await page.getByLabel('Name', { exact: false }).first().fill(CLIENT);
    await page.getByLabel('Notes', { exact: false }).first().fill('Created by Playwright');
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /create|save|add/i }).click();
    await expect(page.getByText(CLIENT).first()).toBeVisible();

    // Group
    await page.getByRole('button', { name: /new group|add group|create group/i }).first().click();
    const gDialog = page.getByRole('dialog');
    await gDialog.getByLabel(/client/i).selectOption({ label: CLIENT });
    await gDialog.getByLabel(/^(name|group name)/i).fill(GROUP);
    await gDialog.getByRole('button', { name: /create|save|add/i }).click();
    await expect(page.getByText(GROUP).first()).toBeVisible();

    // Server: the Add server dialog no longer asks for client/group (version 1
    // is just Add Server). These legacy template/group tests need the fixture
    // inside the new client+group, so create it through the API and verify the
    // UI lists it.
    const ids = await page.evaluate(
      async ([clientName, groupName, srvName]: string[]) => {
        const cj = (await (await fetch('/api/v1/clients')).json()) as { clients: { id: string; name: string }[] };
        const client = cj.clients.find((c) => c.name === clientName);
        if (!client) throw new Error('client not found: ' + clientName);
        const gj = (await (await fetch(`/api/v1/groups?client_id=${client.id}`)).json()) as { groups: { id: string; name: string }[] };
        const group = gj.groups.find((g) => g.name === groupName);
        if (!group) throw new Error('group not found: ' + groupName);
        const res = await fetch('/api/v1/servers', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ name: srvName, hostname: `${srvName}.example.test`, client_id: client.id, group_id: group.id }),
        });
        if (!res.ok) throw new Error('create server failed: ' + res.status + ' ' + (await res.text()));
        return { client_id: client.id, group_id: group.id };
      },
      [CLIENT, GROUP, SERVER],
    );
    expect(ids.group_id).toBeTruthy();
    await page.goto('/servers');
    await expect(page.getByRole('link', { name: SERVER })).toBeVisible();
  });

  test('add server dialog shows a one-time install and uninstall command', async ({ page }) => {
    await login(page);
    await page.goto('/servers');
    await page.getByRole('button', { name: /add server/i }).first().click();
    const d = page.getByRole('dialog');
    await d.getByLabel(/^name/i).fill(`${SERVER}-dlg`);
    await d.getByLabel(/hostname/i).fill('dlg.example.test');
    await d.getByLabel(/control panel/i).selectOption('cpanel');
    await d.getByLabel(/tags/i).fill('e2e, test');
    await d.getByLabel(/notes/i).fill('created by playwright');
    await d.getByRole('button', { name: /^save$/i }).click();
    await expect(d.getByText('Install the agent')).toBeVisible();
    const pres = d.locator('pre');
    await expect(pres.first()).toContainText('curl -fsSL http');
    const texts = await pres.allInnerTexts();
    expect(texts.some((t) => t.includes('--token='))).toBeTruthy();
    expect(texts.some((t) => t.trim() === 'sudo gbackup-agent-uninstall')).toBeTruthy();
    expect(texts.some((t) => t.includes('--uninstall'))).toBeTruthy();
    await d.getByRole('button', { name: 'Done' }).click();

    // The server row and fields read back from the hub, then clean it up.
    const created = await page.evaluate(async (n: string) => {
      const lj = (await (await fetch('/api/v1/servers')).json()) as {
        servers: { id: string; name: string; tags: string[]; client_name: string; panel_hint: string; last_seen_at: string | null; install_status: string }[];
      };
      const s = lj.servers.find((x) => x.name === n);
      if (!s) return null;
      const out = { id: s.id, tags: s.tags, client_name: s.client_name, panel_hint: s.panel_hint, last_seen_at: s.last_seen_at, install_status: s.install_status };
      await fetch(`/api/v1/servers/${s.id}`, { method: 'DELETE' });
      return out;
    }, `${SERVER}-dlg`);
    expect(created).not.toBeNull();
    expect(created!.tags).toEqual(['e2e', 'test']);
    expect(created!.client_name).toBe('Default');
    expect(created!.panel_hint).toBe('cpanel');
    expect(created!.last_seen_at).toBeNull();
  });

  test('issue bundle and run fake agent', async ({ page }) => {
    test.skip(!AGENT_BIN, 'GBACKUP_AGENT_BIN not set; skipping agent sync part');
    await login(page);
    await page.goto('/servers');
    await page.getByRole('link', { name: SERVER }).click();
    await page.getByRole('button', { name: /issue bundle/i }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /issue bundle/i }).click();
    await expect(dialog.getByText(/Bundle for/i)).toBeVisible();
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      dialog.getByRole('button', { name: /download bundle/i }).click(),
    ]);
    bundlePath = path.join(os.tmpdir(), `agent-${SERVER}.json`);
    await download.saveAs(bundlePath);
    expect(fs.statSync(bundlePath).size).toBeGreaterThan(100);
    await dialog.getByRole('button', { name: 'Done' }).click();

    startAgent(bundlePath);
    await page.reload();
    await expect(page.getByText('healthy').first()).toBeVisible({ timeout: 30_000 });
  });

  test('create template and assign to group', async ({ page }) => {
    await login(page);
    await page.goto('/jobs');
    await page.getByRole('button', { name: /new template|add template|create template/i }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel(/^name/i).fill(TEMPLATE);
    await dialog.getByLabel(/job name/i).fill(JOB);
    await dialog.getByLabel(/scope/i).selectOption({ label: CLIENT });
    await dialog.getByLabel(/schedule/i).first().selectOption('daily');
    await dialog.getByLabel(/minute/i).fill('30');
    await dialog.getByLabel(/^hour/i).fill('2');
    await expect(dialog.getByText(/Daily at 02:30/)).toBeVisible();
    await dialog.getByRole('button', { name: /create|save|add/i }).click();
    await expect(page.getByText(TEMPLATE).first()).toBeVisible();

    // Switch to assignments tab
    await page.getByRole('tab', { name: /assignments/i }).click().catch(async () => {
      await page.getByRole('button', { name: /assignments/i }).click();
    });
    await page.getByRole('button', { name: /assign template|new assignment|add assignment|assign/i }).first().click();
    const aDialog = page.getByRole('dialog');
    await aDialog.getByLabel(/template/i).selectOption({ label: `${TEMPLATE} (${CLIENT})` });
    await aDialog.locator('#as-group').selectOption({ label: `${CLIENT} · ${GROUP}` });
    await aDialog.getByRole('button', { name: /create|save|assign/i }).click();
    await expect(page.getByText(TEMPLATE).first()).toBeVisible();
  });

  test('drift shows the missing job after agent sync', async ({ page }) => {
    test.skip(!AGENT_BIN, 'GBACKUP_AGENT_BIN not set');
    startAgent(bundlePath);
    await login(page);
    await page.goto('/drift');
    await page.getByRole('button', { name: /recompute drift/i }).click();
    await expect(page.getByText(JOB).first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(/missing/i).first()).toBeVisible();
  });

  test('apply template needs confirmation, then the job is visible', async ({ page }) => {
    test.skip(!AGENT_BIN, 'GBACKUP_AGENT_BIN not set');
    await login(page);
    await page.goto('/drift');
    // Scope to this run's job (the shared test DB may hold drift from earlier runs).
    await page
      .getByRole('row')
      .filter({ hasText: JOB })
      .getByRole('button', { name: /apply template/i })
      .click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /create apply command/i }).click();
    // awaiting_confirm command must NOT run yet
    await page.goto('/commands');
    const row = page.getByRole('row').filter({ hasText: SERVER }).first();
    await expect(row.getByText('apply_template')).toBeVisible();
    await expect(row.getByText('awaiting confirm')).toBeVisible();

    // Confirm it in the UI
    // The row confirm button opens the confirm dialog.
    await row.getByRole('button', { name: /^confirm$/i }).click();
    const cDialog = page.getByRole('dialog');
    await cDialog.getByRole('button', { name: /^confirm$/i }).click();
    await expect(row.getByText('pending', { exact: true })).toBeVisible();

    // The running fake agent picks the confirmed command up on its next poll
    // (the hub poll interval is 10s in the e2e setup).
    await expect(async () => {
      await page.reload();
      await expect(page.getByRole('row').filter({ hasText: SERVER }).first().getByText('succeeded')).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 45_000, intervals: [2_000] });
    await page.goto('/servers');
    await page.getByRole('link', { name: SERVER }).click();
    await page.getByRole('tab', { name: 'Jobs' }).click();
    await expect(page.getByRole('cell', { name: JOB, exact: true })).toBeVisible({ timeout: 15_000 });
  });
});
