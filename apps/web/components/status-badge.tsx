'use client';

import type { Messages } from '@/lib/i18n';

export function StatusBadge({ online, messages }: { online: boolean; messages: Messages }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border-hairline)] bg-[var(--surface-2)] px-2.5 py-0.5 text-xs font-medium text-[var(--text-primary)]">
      <svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10" className="shrink-0">
        {online ? (
          <circle cx="5" cy="5" r="4" fill="var(--status-good)" />
        ) : (
          <path d="M2 2 L8 8 M8 2 L2 8" stroke="var(--status-critical)" strokeWidth="2" strokeLinecap="round" />
        )}
      </svg>
      <span>{online ? messages.statusOnline : messages.statusOffline}</span>
    </span>
  );
}
