import { expect, test, type Page } from '@playwright/test';
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

// Drives the real stack started by scripts/e2e.sh. Tests share one browser
// page and run in order, like an operator installing InfraVey for the first time.
test.describe.configure({ mode: 'serial' });

function env(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set; run the suite through scripts/e2e.sh`);
  return value;
}

const owner = { email: 'e2e-owner@example.invalid', password: `e2e-${randomBytes(12).toString('hex')}` };
const nodeName = 'e2e-node';
const workDir = env('E2E_WORK_DIR');
const stateDir = path.join(workDir, 'agent-state');

class Agent {
  private proc: ChildProcess | null = null;
  log = '';

  enroll(token: string) {
    mkdirSync(stateDir, { mode: 0o700, recursive: true });
    const tokenFile = path.join(workDir, 'enrollment-token');
    writeFileSync(tokenFile, `${token}\n`, { mode: 0o600 });
    const res = spawnSync(
      env('E2E_AGENT_BIN'),
      ['enroll', '--server', env('E2E_BASE_URL'), '--ca', env('E2E_TLS_CA'), '--token-file', tokenFile, '--state-dir', stateDir],
      { encoding: 'utf8', timeout: 20_000 },
    );
    expect(res.status, res.stderr).toBe(0);
    expect(res.stdout).toContain('Enrollment successful.');
  }

  start() {
    this.log = '';
    this.proc = spawn(env('E2E_AGENT_BIN'), ['run'], {
      env: {
        ...process.env,
        INFRAVEY_AGENT_ADDRESS: env('E2E_AGENT_ADDRESS'),
        INFRAVEY_AGENT_CA: env('E2E_TLS_CA'),
        INFRAVEY_AGENT_STATE_DIR: stateDir,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    const append = (chunk: Buffer) => {
      this.log += chunk.toString();
    };
    this.proc.stdout?.on('data', append);
    this.proc.stderr?.on('data', append);
  }

  async stop() {
    const proc = this.proc;
    if (!proc || proc.exitCode !== null) return;
    const exited = new Promise((resolve) => proc.once('exit', resolve));
    proc.kill('SIGTERM');
    await exited;
    this.proc = null;
  }
}

const agent = new Agent();
let page: Page;
const consoleErrors: string[] = [];
const failedResponses: string[] = [];

test.beforeAll(async ({ browser }) => {
  page = await browser.newPage();
  // HTTP failures are tracked by URL below; the console repeats them without one.
  page.on('console', (msg) => {
    if (msg.type() === 'error' && !msg.text().startsWith('Failed to load resource')) consoleErrors.push(msg.text());
  });
  page.on('response', (res) => {
    if (res.status() >= 400) failedResponses.push(`${res.status()} ${res.request().method()} ${new URL(res.url()).pathname}`);
  });
  page.on('pageerror', (err) => consoleErrors.push(err.message));
});

test.afterAll(async () => {
  await agent.stop();
  await page?.close();
});

test('first visit requires setup; a wrong setup token is rejected', async () => {
  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  await page.getByLabel('Email').fill(owner.email);
  await page.getByLabel('Password').fill(owner.password);
  await page.getByLabel('Setup token').fill('wrong-token');
  await page.getByRole('button', { name: 'Complete setup' }).click();
  await expect(page.locator('form').getByRole('alert')).toBeVisible();
  await expect(page).toHaveURL(/\/setup$/);
});

test('setup creates the first owner once, then login works', async () => {
  await page.getByLabel('Setup token').fill(readFileSync(env('E2E_SETUP_TOKEN_FILE'), 'utf8').trim());
  await page.getByRole('button', { name: 'Complete setup' }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto('/setup');
  await expect(page).toHaveURL(/\/login$/, { timeout: 5_000 });

  await page.getByLabel('Email').fill(owner.email);
  await page.getByLabel('Password').fill('not-the-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.locator('form').getByRole('alert')).toBeVisible();
  await page.getByLabel('Password').fill(owner.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole('heading', { name: 'Fleet overview' })).toBeVisible();
  await expect(page.getByText('No nodes are enrolled yet.', { exact: false })).toBeVisible();
});

test('an enrollment token from Settings enrolls a real agent that appears without reloading', async () => {
  await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Settings' }).click();
  await page.getByLabel('Node name').fill(nodeName);
  await page.getByRole('button', { name: 'Generate token' }).click();
  const token = (await page.locator('pre').innerText()).trim();
  expect(token.length).toBeGreaterThan(30);
  agent.enroll(token);

  await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Nodes' }).click();
  const row = page.getByRole('row', { name: new RegExp(nodeName) });
  await expect(row).toBeVisible();
  await expect(row).toContainText('Offline');
  agent.start();
  // No reload: the list refreshes itself every 10 s.
  await expect(row).toContainText('Online', { timeout: 30_000 });
});

test('node detail shows measured metrics and aggregated windows', async () => {
  await page.getByRole('link', { name: nodeName }).click();
  await expect(page.getByRole('heading', { name: nodeName })).toBeVisible();
  await expect(page.getByText(/Agent certificate: valid until/)).toBeVisible();
  // Tiles fill in once at least two samples exist (CPU and rates need a delta).
  const cpuTile = page.locator('div', { has: page.getByText('CPU utilization', { exact: true }) }).locator('p.text-2xl').first();
  await expect(cpuTile).toHaveText(/^\d+(\.\d)?%$/, { timeout: 30_000 });
  await expect(page.getByText(/^RX [\d.,]+ (bit|kbit|Mbit|Gbit)\/s$/)).toBeVisible({ timeout: 30_000 });

  await page.getByRole('button', { name: 'Last 6 h' }).click();
  await expect(page.getByRole('button', { name: 'Last 6 h' })).toHaveAttribute('aria-pressed', 'true');
  // The first 1-minute bucket appears after Core's 30 s rollup.
  await expect(page.getByText('1-minute averages').first()).toBeVisible({ timeout: 60_000 });
  await page.getByRole('button', { name: 'Last 5 min' }).click();
  await expect(page.getByText('1-minute averages')).toHaveCount(0);
});

test('language and theme preferences apply immediately', async () => {
  await page.getByLabel('Language').selectOption('ko');
  await expect(page.getByRole('button', { name: '새로고침' })).toBeVisible();
  await page.getByLabel('테마').selectOption('dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.reload();
  await expect(page.getByRole('button', { name: '새로고침' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.getByLabel('언어').selectOption('en');
  await page.getByLabel('Theme').selectOption('system');
  await expect(page.getByRole('button', { name: 'Refresh' })).toBeVisible();
});

test('the detail page has no horizontal overflow at phone width', async () => {
  await page.setViewportSize({ width: 390, height: 844 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(overflow).toBe(false);
  await page.setViewportSize({ width: 1280, height: 900 });
});

test('a stopped agent turns offline without reloading', async () => {
  const badge = page.getByRole('heading', { name: nodeName }).locator('xpath=following-sibling::span[1]');
  await expect(badge).toHaveText('Online');
  await agent.stop();
  // Core marks a node offline 30 s after its last report; the page polls every 10 s.
  await expect(badge).toHaveText('Offline', { timeout: 60_000 });
});

test('revoking the node credential locks the agent out', async () => {
  page.once('dialog', (dialog) => dialog.accept());
  await page.getByRole('button', { name: 'Revoke node credential' }).click();
  await expect(page.getByText('Node credential revoked.')).toBeVisible();
  await expect(page.getByText('Agent certificate: Revoked')).toBeVisible();

  agent.start();
  await expect.poll(() => agent.log, { timeout: 20_000 }).toContain('reporting failed');
  await expect(page.getByRole('heading', { name: nodeName }).locator('xpath=following-sibling::span[1]')).toHaveText('Offline');
  await agent.stop();
});

const viewer = { email: 'e2e-viewer@example.invalid', password: `e2e-${randomBytes(12).toString('hex')}` };
let viewerPage: Page;

test('an owner invites a viewer through a one-time link', async ({ browser }) => {
  await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Members' }).click();
  await expect(page.getByRole('heading', { name: 'Members', level: 1 })).toBeVisible();
  await page.getByLabel('Email').fill(viewer.email);
  await page.getByLabel('Role', { exact: true }).selectOption('viewer');
  await page.getByRole('button', { name: 'Create invitation link' }).click();
  const link = (await page.getByTestId('invite-link').innerText()).trim();
  expect(new URL(link).pathname).toBe('/invite');
  expect(new URL(link).search).toBe('');
  await expect(page.getByRole('list', { name: 'Pending invitations' })).toContainText(viewer.email);

  viewerPage = await (await browser.newContext()).newPage();
  viewerPage.on('console', (msg) => {
    if (msg.type() === 'error' && !msg.text().startsWith('Failed to load resource')) consoleErrors.push(msg.text());
  });
  viewerPage.on('response', (res) => {
    if (res.status() >= 400) failedResponses.push(`${res.status()} ${res.request().method()} ${new URL(res.url()).pathname}`);
  });
  viewerPage.on('pageerror', (err) => consoleErrors.push(err.message));
  await viewerPage.goto(link);
  await expect(viewerPage.getByText(/^Invited as Viewer\./)).toBeVisible();
  // The secret leaves the address bar once it has been read.
  await expect.poll(() => new URL(viewerPage.url()).hash).toBe('');
  await expect(viewerPage.getByLabel('Email')).toHaveValue(viewer.email);
  await viewerPage.getByLabel('Password', { exact: true }).fill(viewer.password);
  await viewerPage.getByLabel('Confirm password').fill(viewer.password);
  await viewerPage.getByRole('button', { name: 'Create account' }).click();
  await expect(viewerPage).toHaveURL(/\/login\?invited=1$/);
  await expect(viewerPage.getByText('Your account is ready.', { exact: false })).toBeVisible();

  // The link is single-use.
  const reused = await viewerPage.context().newPage();
  await reused.goto(link);
  await expect(reused.getByText(/invalid, already used, revoked or expired/)).toBeVisible();
  await reused.close();
});

test('a viewer can read the fleet but sees no management actions', async () => {
  await viewerPage.getByLabel('Email').fill(viewer.email);
  await viewerPage.getByLabel('Password').fill(viewer.password);
  await viewerPage.getByRole('button', { name: 'Sign in' }).click();
  await expect(viewerPage.getByRole('heading', { name: 'Fleet overview' })).toBeVisible();
  const nav = viewerPage.getByRole('navigation', { name: 'Primary' });
  await expect(nav.getByRole('link', { name: 'Members' })).toHaveCount(0);

  await nav.getByRole('link', { name: 'Nodes' }).click();
  await viewerPage.getByRole('link', { name: nodeName }).click();
  await expect(viewerPage.getByRole('heading', { name: nodeName })).toBeVisible();
  await expect(viewerPage.getByRole('button', { name: 'Revoke node credential' })).toHaveCount(0);

  await nav.getByRole('link', { name: 'Settings' }).click();
  await expect(viewerPage.getByText('Your role has read-only access.', { exact: false })).toBeVisible();
  await expect(viewerPage.getByRole('button', { name: 'Generate token' })).toHaveCount(0);
  await expect(viewerPage.getByText('Viewer', { exact: true })).toBeVisible();

  await viewerPage.goto('/members');
  await expect(viewerPage.getByText('Only owners and administrators can manage members.')).toBeVisible();
  // Settings does not poll, so no request is in flight when the account is disabled next.
  await viewerPage.goto('/settings');
});

test('disabling a member signs them out at once', async () => {
  await page.reload();
  const row = page.getByRole('row', { name: new RegExp(viewer.email) });
  await expect(row).toContainText('Active');
  await expect(page.getByRole('row', { name: new RegExp(owner.email) }).getByRole('button')).toHaveCount(0);
  page.once('dialog', (dialog) => dialog.accept());
  await row.getByRole('button', { name: 'Disable' }).click();
  await expect(row).toContainText('Disabled');

  await viewerPage.reload();
  await expect(viewerPage).toHaveURL(/\/login$/);
  await viewerPage.getByLabel('Email').fill(viewer.email);
  await viewerPage.getByLabel('Password').fill(viewer.password);
  await viewerPage.getByRole('button', { name: 'Sign in' }).click();
  await expect(viewerPage.locator('form').getByRole('alert')).toBeVisible();
  await viewerPage.context().close();

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false);
  await page.setViewportSize({ width: 1280, height: 900 });
});

test('the app serves an icon, so browsers do not log a favicon 404', async () => {
  const icon = await page.request.get('/icon.svg');
  expect(icon.status()).toBe(200);
  expect(await page.locator('link[rel="icon"]').count()).toBeGreaterThan(0);
});

test('signing out ends the session', async () => {
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto('/nodes');
  await expect(page).toHaveURL(/\/login$/);
});

test('no unexpected browser errors or failed requests occurred', () => {
  expect(consoleErrors).toEqual([]);
  // Only the rejections the tests provoke on purpose: a wrong setup token, a
  // wrong password and a disabled member's login. (The reused invitation link
  // is opened in an untracked page; its rejection is asserted on screen.)
  expect(failedResponses).toEqual(['403 POST /api/v1/setup', '401 POST /api/v1/auth/login', '401 POST /api/v1/auth/login']);
});
