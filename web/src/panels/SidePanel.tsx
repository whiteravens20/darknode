// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type CSSProperties, useState } from 'react';
import type { RunState } from '../api';
import { Icon, type IconName } from '../icons/Icon';
import { BankPanel } from './Bank';
import { ConnectionPanel, type ConnectionView } from './Connection';
import { ContractsPanel } from './Contracts';
import { FilesPanel } from './Files';
import { GatewayPanel } from './Gateway';
import { LogPanel } from './Log';
import { SoftwarePanel } from './Software';
import { ServersPanel } from './Servers';
import type { Ask, Command } from './ui';

export const TABS = [
  { id: 'servers', label: 'Servers', icon: 'server' },
  { id: 'connection', label: 'Connection', icon: 'plug-connected' },
  { id: 'files', label: 'Files', icon: 'files' },
  { id: 'log', label: 'Log', icon: 'list-details' },
  { id: 'contracts', label: 'Contracts', icon: 'briefcase' },
  { id: 'bank', label: 'Bank', icon: 'building-bank' },
  { id: 'software', label: 'Software', icon: 'apps' },
  { id: 'gateway', label: 'Gateway', icon: 'device-desktop' },
] as const satisfies readonly { id: string; label: string; icon: IconName }[];

export type TabId = (typeof TABS)[number]['id'];

/** CONNECTED are the tabs a connection is worked from, framed together while one is up. */
const CONNECTED: readonly TabId[] = ['connection', 'files', 'log'];

/**
 * SidePanel is the left of the page: a strip with every tab, each an icon
 * with its name, and the panel of the tab picked beside it. Which tab is
 * picked is kept above it, as a click on the map can move it too.
 *
 * A click in the panel gives the keyboard back to the command line, as a click
 * on the terminal does, even one that sends nothing: after picking a tab, the
 * next thing typed is a command. A button pressed from the keyboard keeps it,
 * so that the panel can still be walked with Tab.
 */
export function SidePanel({
  run,
  tab,
  onTab,
  onCommand,
  onAsk,
  onFocusLine,
  style,
}: {
  run: RunState;
  tab: TabId;
  onTab: (tab: TabId) => void;
  onCommand: Command;
  onAsk: Ask;
  onFocusLine: () => void;
  style?: CSSProperties;
}) {
  const current = TABS.find((t) => t.id === tab) ?? TABS[0];
  // The tab of the Connection panel picked, with the server it was picked
  // on: a new connection starts on the way in.
  const [picked, setPicked] = useState<{ ip: string; view: ConnectionView } | null>(null);
  const ip = run.connection?.target.ip;
  const view = picked !== null && picked.ip === ip ? picked.view : 'way-in';
  const connected = run.connection !== null;
  const button = (t: (typeof TABS)[number]) => {
    const isPicked = tab === t.id;
    return (
      <button
        key={t.id}
        type="button"
        role="tab"
        id={`tab-${t.id}`}
        aria-selected={isPicked}
        aria-controls="panel-body"
        onClick={() => onTab(t.id)}
        className={`relative flex flex-col items-center gap-1 rounded-lg px-1 py-2 text-[11px] font-medium transition-colors focus-visible:outline-2 focus-visible:outline-emerald-400 ${
          isPicked
            ? 'bg-emerald-500/10 text-emerald-300'
            : 'text-neutral-500 hover:bg-white/[0.04] hover:text-neutral-200'
        }`}
      >
        {isPicked && (
          <span
            aria-hidden
            className="absolute inset-y-2 left-0 w-0.5 rounded-full bg-emerald-400"
          />
        )}
        <Icon name={t.icon} className="size-5" />
        {t.label}
      </button>
    );
  };
  // The tabs a connection is worked from stand next to each other, framed
  // in the colour of the connection while one is up.
  const first = TABS.findIndex((t) => CONNECTED.includes(t.id));
  const last = first + CONNECTED.length;
  return (
    <aside
      aria-label="Panel"
      style={style}
      onClick={(event) => {
        if (event.detail > 0) onFocusLine();
      }}
      className="flex min-h-0 min-w-[20rem] shrink-0 gap-2"
    >
      <div
        role="tablist"
        aria-label="Panels"
        aria-orientation="vertical"
        className="flex w-[4.75rem] shrink-0 flex-col gap-1 overflow-y-auto py-1"
      >
        {TABS.slice(0, first).map(button)}
        <div
          className={`flex flex-col gap-1 rounded-xl border p-0.5 transition-colors ${
            connected ? 'border-amber-300/40' : 'border-transparent'
          }`}
        >
          {TABS.slice(first, last).map(button)}
        </div>
        {TABS.slice(last).map(button)}
      </div>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-white/[0.06] bg-neutral-900/40">
        <div className="flex h-9 shrink-0 items-center gap-2 border-b border-white/5 px-3 text-neutral-400">
          <Icon name={current.icon} />
          <h2 className="text-xs font-semibold tracking-wide text-neutral-300">{current.label}</h2>
        </div>
        <div
          id="panel-body"
          role="tabpanel"
          aria-labelledby={`tab-${tab}`}
          className="min-h-0 flex-1 overflow-y-auto p-3 font-mono text-sm"
        >
          {tab === 'servers' && <ServersPanel run={run} onCommand={onCommand} />}
          {tab === 'connection' && (
            <ConnectionPanel
              run={run}
              view={view}
              onView={(v) => ip !== undefined && setPicked({ ip, view: v })}
              onCommand={onCommand}
            />
          )}
          {tab === 'files' && (
            <FilesPanel run={run} onCommand={onCommand} onAsk={onAsk} onFocusLine={onFocusLine} />
          )}
          {tab === 'log' && <LogPanel run={run} onCommand={onCommand} onFocusLine={onFocusLine} />}
          {tab === 'contracts' && <ContractsPanel run={run} onCommand={onCommand} />}
          {tab === 'bank' && <BankPanel run={run} onCommand={onCommand} />}
          {tab === 'software' && <SoftwarePanel run={run} onCommand={onCommand} />}
          {tab === 'gateway' && <GatewayPanel run={run} onCommand={onCommand} />}
        </div>
      </div>
    </aside>
  );
}
