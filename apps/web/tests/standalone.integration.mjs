import test from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import { spawn } from 'node:child_process';
import path from 'node:path';

const WEB_DIR = path.resolve(import.meta.dirname, '..');
const STANDALONE_SERVER = path.join(WEB_DIR, '.next', 'standalone', 'server.js');

async function waitForServer(url, timeoutMs = 15_000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url, { redirect: 'manual' });
      if (res.status > 0) return;
    } catch {
      // retry until ready
    }
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`Timed out waiting for ${url}`);
}

test('standalone server proxies /api/v1/* via runtime CORE_INTERNAL_URL and enforces auth/SSR', async (t) => {
  const seen = [];
  const mockCore = http.createServer((req, res) => {
    seen.push({ method: req.method, url: req.url, origin: req.headers.origin, host: req.headers.host, cookie: req.headers.cookie });
    if (req.url === '/api/v1/setup' && req.method === 'GET') {
      res.writeHead(200, { 'content-type': 'application/json', 'x-request-id': req.headers['x-request-id'] || 'core-generated-id' });
      res.end(JSON.stringify({ initialized: true }));
      return;
    }
    if (req.url === '/api/v1/auth/login' && req.method === 'POST') {
      res.writeHead(204, { 'set-cookie': 'infravey_session=tok123; Path=/; HttpOnly; SameSite=Lax' });
      res.end();
      return;
    }
    if (req.url === '/api/v1/auth/me' && req.method === 'GET') {
      if ((req.headers.cookie || '').includes('infravey_session=tok123')) {
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ id: 'u1', email: 'ops@example.com', role: 'admin', organization_id: 'org1' }));
      } else {
        res.writeHead(401, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ error: { code: 'unauthorized', message: 'Login required' } }));
      }
      return;
    }
    if (req.url === '/api/v1/nodes' && req.method === 'GET') {
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(
        JSON.stringify({
          items: [
            {
              id: 'node-1',
              name: 'edge-01',
              hostname: 'edge-01.internal',
              os: 'linux',
              arch: 'amd64',
              last_seen_at: '2026-12-18T10:00:00Z',
              online: true,
              capabilities: ['metrics'],
            },
          ],
        }),
      );
      return;
    }
    res.writeHead(404, { 'content-type': 'application/json' });
    res.end(JSON.stringify({ error: { code: 'not_found', message: 'Not found' } }));
  });

  await new Promise((resolve) => mockCore.listen(0, '127.0.0.1', resolve));
  const corePort = mockCore.address().port;
  t.after(() => mockCore.close());

  const webPort = corePort + 1000;
  const child = spawn(process.execPath, [STANDALONE_SERVER], {
    cwd: path.join(WEB_DIR, '.next', 'standalone'),
    env: {
      ...process.env,
      PORT: String(webPort),
      HOSTNAME: '127.0.0.1',
      CORE_INTERNAL_URL: `http://127.0.0.1:${corePort}`,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  t.after(() => child.kill('SIGTERM'));

  const baseUrl = `http://127.0.0.1:${webPort}`;
  await waitForServer(`${baseUrl}/login`);

  // 1. Proxy forwards GET /api/v1/setup to runtime CORE_INTERNAL_URL (not baked core:8080)
  const setupRes = await fetch(`${baseUrl}/api/v1/setup`, { headers: { 'x-request-id': 'req-abc-123' } });
  assert.equal(setupRes.status, 200);
  assert.deepEqual(await setupRes.json(), { initialized: true });
  assert.equal(setupRes.headers.get('x-request-id'), 'req-abc-123');

  // 1b. Bodies over 64 KiB are rejected before reaching core (declared and chunked)
  const before = seen.length;
  const oversized = await fetch(`${baseUrl}/api/v1/auth/login`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: baseUrl },
    body: 'x'.repeat(64 * 1024 + 1),
  });
  assert.equal(oversized.status, 413);
  assert.equal((await oversized.json()).error.code, 'payload_too_large');
  const chunked = await new Promise((resolve, reject) => {
    const req = http.request(`${baseUrl}/api/v1/auth/login`, { method: 'POST', headers: { 'content-type': 'application/json', 'transfer-encoding': 'chunked' } }, resolve);
    req.on('error', reject);
    for (let i = 0; i < 9; i++) req.write('y'.repeat(8 * 1024));
    req.end();
  });
  assert.equal(chunked.statusCode, 413);
  chunked.resume();
  assert.equal(seen.length, before);

  // 2. Proxy preserves Origin and forwards Set-Cookie on POST /api/v1/auth/login
  const loginRes = await fetch(`${baseUrl}/api/v1/auth/login`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: baseUrl },
    body: JSON.stringify({ email: 'ops@example.com', password: 'secret' }),
  });
  assert.equal(loginRes.status, 204);
  const setCookie = loginRes.headers.get('set-cookie') || '';
  assert.match(setCookie, /infravey_session=tok123/);
  const loginSeen = seen.find((entry) => entry.url === '/api/v1/auth/login');
  assert.equal(loginSeen?.origin, baseUrl);

  // 3. Unauthenticated SSR redirects to /login; authenticated SSR renders node data
  const unauthHome = await fetch(`${baseUrl}/`, { redirect: 'manual' });
  assert.equal(unauthHome.status, 307);
  assert.equal(unauthHome.headers.get('location'), '/login');

  const authHome = await fetch(`${baseUrl}/`, {
    headers: { cookie: 'infravey_session=tok123' },
  });
  assert.equal(authHome.status, 200);
  const html = await authHome.text();
  assert.match(html, /edge-01/);
  assert.match(html, /ops@example\.com/);
});
