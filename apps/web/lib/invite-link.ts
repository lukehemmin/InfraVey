// Invitation tokens travel in the URL fragment: browsers never send the
// fragment to a server or in a Referer header, so the secret stays out of
// access logs and proxies.
const PREFIX = '#token=';

export function buildInviteLink(origin: string, token: string): string {
  return `${origin}/invite${PREFIX}${encodeURIComponent(token)}`;
}

/** Returns the token from a location hash, or null when absent or malformed. */
export function parseInviteFragment(hash: string): string | null {
  if (!hash.startsWith(PREFIX)) return null;
  let token: string;
  try {
    token = decodeURIComponent(hash.slice(PREFIX.length)).trim();
  } catch {
    return null;
  }
  return token.length > 0 && token.length <= 256 ? token : null;
}

const MANAGER_ROLES = new Set(['owner', 'administrator']);

export function canManageMembers(role: string): boolean {
  return MANAGER_ROLES.has(role);
}
