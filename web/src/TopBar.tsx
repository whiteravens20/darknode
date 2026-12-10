// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useEffect, useState } from 'react';
import type { OwnRecord, RunState } from './api';
import { formatWorldTime } from './format';
import { Icon, type IconName } from './icons/Icon';
import { dollars } from './panels/ui';
import { setSound, soundOn, watchSound } from './sound';
import type { useStream } from './useStream';

type Stream = ReturnType<typeof useStream>;

/**
 * TopBar says who is playing and where the run stands, each in a chip of its
 * own: an icon, and the value alone as its text. What a chip is, the chip's
 * title says.
 */
export function TopBar({
  username,
  snapshot,
  status,
}: {
  username: string;
  snapshot: Stream['snapshot'];
  status: Stream['status'];
}) {
  const run = snapshot?.run;
  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b border-white/5 bg-black/30 px-3 font-mono text-xs">
      <span className="mr-1 flex items-center gap-2 font-sans text-sm font-semibold tracking-tight text-neutral-100">
        <img src="/favicon.svg" alt="" width={22} height={22} />
        DarkNode
      </span>
      <Divider />
      <span className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
        <Chip icon="user-circle" title="Agent">
          {username}
        </Chip>
        {snapshot && (
          <Chip icon="clock" title="World time">
            {formatWorldTime(snapshot.world_time)}
          </Chip>
        )}
        {run ? (
          <>
            <Divider />
            <Chip icon="coin" title="Balance" tone={run.balance.clean < 0 ? 'danger' : 'plain'}>
              {dollars(run.balance.clean)}
            </Chip>
            <Chip icon="star" title="Reputation">
              rep {run.reputation}
            </Chip>
            <Chip icon="topology-star-3" title="Addresses you know">
              {run.known.length} links
            </Chip>
            <Divider />
            <Chip
              icon={run.connection ? 'plug-connected' : 'plug'}
              title="Connection"
              tone={run.connection ? 'warn' : 'plain'}
              give={4}
            >
              {connectionText(run.connection)}
            </Chip>
            {run.trace && (
              // Past half way the trace makes itself felt.
              <Chip icon="radar" title="Trace" tone="danger" pulse={run.trace.progress >= 0.5}>
                {traceText(run.trace)}
              </Chip>
            )}
            {run.investigations && run.investigations.length > 0 && (
              <Chip icon="spy" title="Investigations" tone="danger" give={2}>
                {run.investigations.map(investigationText).join(' · ')}
              </Chip>
            )}
            {run.record && run.record.standing > 0 && (
              <Chip icon="fingerprint" title={recordTitle(run.record)} tone="danger">
                record {run.record.standing}/{run.record.prison}
              </Chip>
            )}
            {working(run).length > 0 && (
              <Chip icon="cpu" title="Running programs" tone="good">
                {working(run).join(' · ')}
              </Chip>
            )}
          </>
        ) : (
          <span className="ml-1 shrink-0 text-neutral-500">no run &mdash; type `run new`</span>
        )}
      </span>
      <span className="flex shrink-0 items-center gap-1">
        <SoundSwitch />
        <span
          title={streamTitle(status)}
          className="flex size-7 items-center justify-center rounded-full"
        >
          <span
            className={`size-2 rounded-full ${
              status === 'live'
                ? 'bg-emerald-400 shadow-[0_0_8px_var(--color-emerald-400)]'
                : 'bg-amber-400'
            }`}
          />
        </span>
      </span>
    </header>
  );
}

const tones = {
  plain: 'border-white/5 bg-white/[0.03] text-neutral-300',
  good: 'border-emerald-500/20 bg-emerald-500/10 text-emerald-200',
  warn: 'border-amber-500/25 bg-amber-500/10 text-amber-200',
  danger: 'border-rose-500/30 bg-rose-500/10 text-rose-200',
};

/**
 * Chip is one thing the bar says. A short value is always shown whole; a long
 * one — a server's name, the programs at work — gives way when the bar is
 * full, the more readily the higher its give, cut short on the screen and kept
 * whole in the page, where a screen reader and the tests still find it.
 */
function Chip({
  icon,
  title,
  tone = 'plain',
  give = 0,
  pulse = false,
  children,
}: {
  icon: IconName;
  title: string;
  tone?: keyof typeof tones;
  give?: number;
  /** pulse makes the chip throb, where the browser allows motion. */
  pulse?: boolean;
  children: ReactNode;
}) {
  return (
    <span
      title={title}
      style={give > 0 ? { flexShrink: give } : undefined}
      className={`inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 ${
        give > 0 ? 'max-w-[26rem] min-w-[7rem]' : ''
      } ${pulse ? 'motion-safe:animate-pulse' : ''} ${tones[tone]}`}
    >
      <Icon name={icon} className="size-3.5 opacity-70" />
      <span className="truncate">{children}</span>
    </span>
  );
}

/**
 * recordTitle is what the record's chip says on hover: where the record is
 * kept, and every entry that stands on it.
 */
function recordTitle(record: OwnRecord): string {
  const standing = record.entries.filter((e) => !e.cleared || e.back);
  return [`Your record, kept at ${record.keeper}:`, ...standing.map((e) => e.text)].join('\n');
}

function Divider() {
  return <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-white/10" />;
}

/** SoundSwitch turns the game's sounds on and off; the choice is kept. */
function SoundSwitch() {
  const [on, setOn] = useState(soundOn());
  useEffect(() => watchSound(setOn), []);
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={on ? 'sound on' : 'sound off'}
      onClick={() => setSound(!on)}
      className="flex size-7 items-center justify-center rounded-full text-neutral-400 hover:bg-white/5 hover:text-emerald-300 focus-visible:outline focus-visible:outline-emerald-400"
    >
      <Icon name={on ? 'volume' : 'volume-off'} />
    </button>
  );
}

/** working is every program at work: those on the connection, and AddressProbe. */
function working(run: RunState): string[] {
  return [
    ...(run.connection?.tools ?? []).map(
      (tool) => `${tool.name} ${Math.round(tool.progress * 100)}%`,
    ),
    ...(run.probe ? [`AddressProbe ${Math.round(run.probe.progress * 100)}%`] : []),
  ];
}

/** investigationText is what the status bar says the Informant knows of a walk. */
function investigationText(investigation: NonNullable<RunState['investigations']>[number]): string {
  const reach = investigation.reach;
  if (reach === null) return `investigated by ${investigation.by}`;
  return `investigated by ${investigation.by}: ${reach.passed} of ${reach.relays} relays`;
}

/** traceText is what the status bar says about the trace. */
function traceText(trace: NonNullable<RunState['trace']>): string {
  const percent = Math.round(trace.progress * 100);
  if (!trace.exact) return `trace past ${percent}%`;
  return `trace ${percent}% on ${trace.hop_name}`;
}

/** connectionText is what the status bar says about the connection. */
function connectionText(connection: RunState['connection']): string {
  if (connection === null) return 'not connected';
  const where = `${connection.target.name} (${connection.target.ip})`;
  if (connection.state === 'CONNECTING') return `connecting to ${where}`;
  return connection.root ? `root on ${where}` : `on ${where}`;
}

function streamTitle(status: string): string {
  switch (status) {
    case 'live':
      return 'Connected to the server';
    case 'lost':
      return 'The connection dropped; it will be retried';
    case 'ended':
      return 'The session ended';
    default:
      return 'Connecting…';
  }
}
