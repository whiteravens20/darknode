// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useState } from 'react';
import type { Line } from '../api';

/** Command is what a panel does with a click: it sends the line a player would type. */
export type Command = (line: string) => void;

/** Ask sends a line whose answer the panel shows itself, and hands the answer back. */
export type Ask = (line: string) => Promise<Line[]>;

/** PanelButton is a button that sends one command, or asks before one that cannot be undone. */
export function PanelButton({
  children,
  onClick,
  tone = 'ok',
  type = 'button',
  disabled = false,
}: {
  children: ReactNode;
  onClick?: () => void;
  tone?: 'ok' | 'danger';
  /** type submit sends the form the button is in. */
  type?: 'button' | 'submit';
  /** disabled is a button that cannot be pressed yet. */
  disabled?: boolean;
}) {
  const colours =
    tone === 'danger'
      ? 'border-rose-800 text-rose-300 hover:bg-rose-950 focus-visible:outline-rose-400'
      : 'border-emerald-800 text-emerald-300 hover:bg-emerald-950 focus-visible:outline-emerald-400';
  return (
    <button
      type={type}
      onClick={onClick}
      disabled={disabled}
      className={`border px-2 py-0.5 text-xs focus-visible:outline disabled:cursor-not-allowed disabled:opacity-40 ${colours}`}
    >
      {children}
    </button>
  );
}

/**
 * AskFirst is the button for a click that cannot be undone and costs
 * something — a file destroyed, a contract dropped, money spent. The first
 * click only asks; the command goes out with the answer. What destroys
 * something is drawn in the colour of danger; spending money is not.
 */
export function AskFirst({
  label,
  question,
  confirm,
  keep = 'Keep it',
  tone = 'danger',
  onConfirm,
}: {
  label: string;
  question: string;
  confirm: string;
  keep?: string;
  tone?: 'ok' | 'danger';
  onConfirm: () => void;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <PanelButton tone={tone} onClick={() => setAsking(true)}>
        {label}…
      </PanelButton>
    );
  }
  return (
    <>
      <span className={`text-xs ${tone === 'danger' ? 'text-rose-300' : 'text-neutral-300'}`}>
        {question}
      </span>
      <PanelButton
        tone={tone}
        onClick={() => {
          setAsking(false);
          onConfirm();
        }}
      >
        {confirm}
      </PanelButton>
      <PanelButton onClick={() => setAsking(false)}>{keep}</PanelButton>
    </>
  );
}

/** dollars writes an amount of money the way the game does. */
export function dollars(amount: number): string {
  return `${amount < 0 ? '-' : ''}$${Math.abs(amount).toLocaleString('en')}`;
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
