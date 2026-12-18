import test from 'node:test';
import assert from 'node:assert/strict';
import { buildInviteLink, canManageMembers, parseInviteFragment } from '../lib/invite-link.ts';

test('invite links carry the token in the fragment and round-trip', () => {
  const token = 'abc-DEF_123';
  const link = buildInviteLink('https://infravey.example', token);
  assert.equal(link, 'https://infravey.example/invite#token=abc-DEF_123');
  const url = new URL(link);
  assert.equal(url.search, '');
  assert.equal(url.pathname, '/invite');
  assert.equal(parseInviteFragment(url.hash), token);
});

test('malformed or missing fragments yield no token', () => {
  for (const hash of ['', '#', '#token=', '#other=abc', '#token=%E0%A4%A', `#token=${'a'.repeat(257)}`]) {
    assert.equal(parseInviteFragment(hash), null, hash);
  }
});

test('only owners and administrators manage members', () => {
  assert.equal(canManageMembers('owner'), true);
  assert.equal(canManageMembers('administrator'), true);
  assert.equal(canManageMembers('operator'), false);
  assert.equal(canManageMembers('viewer'), false);
  assert.equal(canManageMembers(''), false);
});
