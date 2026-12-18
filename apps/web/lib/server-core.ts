import { headers } from 'next/headers';

export async function serverCoreFetch<T>(path: string): Promise<{ ok: true; data: T } | { ok: false; status: number }> {
  const incoming = await headers();
  const forward = new Headers({ accept: 'application/json' });
  for (const key of ['cookie', 'host', 'origin', 'x-forwarded-host', 'x-forwarded-proto']) {
    const value = incoming.get(key);
    if (value !== null) forward.set(key, value);
  }
  try {
    const target = new URL(`/api/v1${path}`, process.env.CORE_INTERNAL_URL || 'http://core:8080');
    const res = await fetch(target, { headers: forward, cache: 'no-store', redirect: 'manual', signal: AbortSignal.timeout(5_000) });
    if (!res.ok) return { ok: false, status: res.status };
    return { ok: true, data: (await res.json()) as T };
  } catch {
    return { ok: false, status: 502 };
  }
}
