// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { ReactNode } from 'react';

/** Command is what a panel does with a click: it sends the line a player would type. */
export type Command = (line: string) => void;

/** PanelButton is a button that sends one command, or asks before one that cannot be undone. */
export function PanelButton({
  children,
  onClick,
  tone = 'ok',
}: {
  children: ReactNode;
  onClick: () => void;
  tone?: 'ok' | 'danger';
}) {
  const colours =
    tone === 'danger'
      ? 'border-rose-800 text-rose-300 hover:bg-rose-950 focus-visible:outline-rose-400'
      : 'border-emerald-800 text-emerald-300 hover:bg-emerald-950 focus-visible:outline-emerald-400';
  return (
    <button
      type="button"
      onClick={onClick}
      className={`border px-2 py-0.5 text-xs focus-visible:outline ${colours}`}
    >
      {children}
    </button>
  );
}

/** Note is what a panel says when it has nothing else to show. */
export function Note({ children }: { children: ReactNode }) {
  return <p className="text-neutral-400">{children}</p>;
}

/** Heading names a part of a panel. */
export function Heading({ id, children }: { id: string; children: ReactNode }) {
  return (
    <h3 id={id} className="mb-1 text-xs font-semibold tracking-wide text-emerald-300 uppercase">
      {children}
    </h3>
  );
}

/**
 * Bar shows how far something has got, from 0 to 1, exactly as the server
 * sent it: nothing is drawn between two of its reports.
 */
export function Bar({
  label,
  value,
  tone = 'ok',
}: {
  label: string;
  value: number;
  tone?: 'ok' | 'danger';
}) {
  const percent = Math.round(Math.min(1, Math.max(0, value)) * 100);
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuenow={percent}
      aria-valuemin={0}
      aria-valuemax={100}
      className="h-1.5 w-full bg-neutral-800"
    >
      <div
        className={`h-full ${tone === 'danger' ? 'bg-rose-500' : 'bg-emerald-500'}`}
        style={{ width: `${percent}%` }}
      />
    </div>
  );
}
