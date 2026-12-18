import type { NextRequest } from 'next/server';

export const runtime = 'nodejs';
export const dynamic = 'force-dynamic';

type Context = { params: Promise<{ segments: string[] }> };

const MAX_BODY_BYTES = 64 * 1024;

class BodyTooLargeError extends Error {}

async function readBodyCapped(request: NextRequest): Promise<Uint8Array | undefined> {
  if (request.method !== 'POST' || !request.body) return undefined;
  const declared = Number(request.headers.get('content-length'));
  if (Number.isFinite(declared) && declared > MAX_BODY_BYTES) throw new BodyTooLargeError();
  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > MAX_BODY_BYTES) {
      await reader.cancel();
      throw new BodyTooLargeError();
    }
    chunks.push(value);
  }
  const body = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    body.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return body;
}

async function proxy(request: NextRequest, { params }: Context) {
  const { segments } = await params;
  if (segments.some((part) => !part || part === '.' || part === '..' || /[/\\]/.test(part))) {
    return Response.json({ error: { code: 'invalid_path', message: 'Invalid API path.' } }, { status: 400 });
  }

  let body: Uint8Array | undefined;
  try {
    body = await readBodyCapped(request);
  } catch (error) {
    if (error instanceof BodyTooLargeError) {
      return Response.json({ error: { code: 'payload_too_large', message: 'Request body exceeds 64 KiB.' } }, {
        status: 413,
        headers: { 'cache-control': 'no-store' },
      });
    }
    return Response.json({ error: { code: 'invalid_body', message: 'Request body could not be read.' } }, {
      status: 400,
      headers: { 'cache-control': 'no-store' },
    });
  }

  try {
    const target = new URL(`/api/v1/${segments.map(encodeURIComponent).join('/')}`, process.env.CORE_INTERNAL_URL || 'http://core:8080');
    target.search = request.nextUrl.search;
    const headers = new Headers();
    // Keep the browser's original Origin and public Host for core's origin check.
    for (const key of ['accept', 'content-type', 'cookie', 'origin', 'host', 'x-forwarded-host', 'x-forwarded-proto', 'x-request-id']) {
      const value = request.headers.get(key);
      if (value !== null) headers.set(key, value);
    }
    const upstream = await fetch(target, {
      method: request.method,
      headers,
      body: body as BodyInit | undefined,
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(15_000),
    });
    if (upstream.status >= 300 && upstream.status < 400) throw new Error('Unexpected upstream redirect');
    const responseHeaders = new Headers({ 'cache-control': 'no-store' });
    for (const key of ['content-type', 'retry-after', 'x-request-id']) {
      const value = upstream.headers.get(key);
      if (value !== null) responseHeaders.set(key, value);
    }
    for (const cookie of upstream.headers.getSetCookie()) responseHeaders.append('set-cookie', cookie);
    return new Response(upstream.body, { status: upstream.status, headers: responseHeaders });
  } catch {
    return Response.json({ error: { code: 'core_unavailable', message: 'The core API is unavailable.' } }, {
      status: 502,
      headers: { 'cache-control': 'no-store' },
    });
  }
}

export { proxy as GET, proxy as POST };
