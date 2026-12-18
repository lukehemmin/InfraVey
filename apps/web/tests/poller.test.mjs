import test from 'node:test';
import assert from 'node:assert/strict';
import { startPoller } from '../lib/poller.ts';

function fakeEnv() {
  const env = {
    visible: true,
    timers: new Map(),
    nextId: 1,
    isVisible: () => env.visible,
    setTimer(fn, ms) {
      const id = env.nextId++;
      env.timers.set(id, { fn, ms });
      return id;
    },
    clearTimer(id) {
      env.timers.delete(id);
    },
    /** Fires every pending timer once. */
    fire() {
      const due = [...env.timers.values()];
      env.timers.clear();
      for (const t of due) t.fn();
    },
  };
  return env;
}

const flush = () => new Promise((resolve) => setImmediate(resolve));

test('poller ticks on the interval and keeps a single pending timer', async () => {
  const env = fakeEnv();
  let calls = 0;
  const poller = startPoller(async () => { calls += 1; }, 10_000, env);
  assert.equal(calls, 0, 'no immediate request: the server already rendered fresh data');
  assert.deepEqual([...env.timers.values()].map((t) => t.ms), [10_000]);
  env.fire();
  await flush();
  env.fire();
  await flush();
  assert.equal(calls, 2);
  assert.equal(env.timers.size, 1);
  poller.stop();
  assert.equal(env.timers.size, 0);
});

test('poller never overlaps a slow tick and keeps polling after a failure', async () => {
  const env = fakeEnv();
  let calls = 0;
  let release;
  const poller = startPoller(() => {
    calls += 1;
    if (calls === 1) return new Promise((resolve) => { release = resolve; });
    return Promise.reject(new Error('core unavailable'));
  }, 1_000, env);
  env.fire();
  await flush();
  assert.equal(env.timers.size, 0, 'no timer while a tick is in flight');
  poller.visibilityChanged();
  assert.equal(calls, 1, 'visibility change does not start a second concurrent tick');
  release();
  await flush();
  assert.equal(env.timers.size, 1);
  env.fire();
  await flush();
  assert.equal(calls, 2);
  assert.equal(env.timers.size, 1, 'a rejected tick still reschedules');
  poller.stop();
});

test('hidden pages make no requests and refresh as soon as they become visible', async () => {
  const env = fakeEnv();
  let calls = 0;
  const poller = startPoller(async () => { calls += 1; }, 1_000, env);
  env.visible = false;
  env.fire();
  await flush();
  assert.equal(calls, 0);
  assert.equal(env.timers.size, 0, 'hidden page stops scheduling');
  poller.visibilityChanged();
  assert.equal(calls, 0, 'still hidden');
  env.visible = true;
  poller.visibilityChanged();
  await flush();
  assert.equal(calls, 1);
  assert.equal(env.timers.size, 1);
  poller.stop();
  env.fire();
  await flush();
  assert.equal(calls, 1, 'stopped poller does nothing');
});
