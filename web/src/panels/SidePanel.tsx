// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useEffect, useState } from 'react';
import type { RunState } from '../api';
import { ConnectionPanel } from './Connection';
import { FilesPanel } from './Files';
import { LogPanel } from './Log';
import { ServersPanel } from './Servers';
import type { Command } from './ui';

const TABS = [
  { id: 'servers', label: 'Servers' },
  { id: 'connection', label: 'Connection' },
  { id: 'files', label: 'Files' },
  { id: 'log', label: 'Log' },
] as const;

type TabId = (typeof TABS)[number]['id'];

/**
 * SidePanel holds the panels beside the terminal, one tab at a time. Opening
 * a connection brings its tab up and closing it brings the servers back, which
 * is where the next click is. The panel can be put away, for a table wider
 * than the terminal beside it.
 *
 * A click in the panel gives the keyboard back to the command line, as a click
 * on the terminal does, even one that sends nothing: after picking a tab, the
 * next thing typed is a command. A button pressed from the keyboard keeps it,
 * so that the panel can still be walked with Tab.
 */
export function SidePanel({
  run,
  onCommand,
  onFocusLine,
}: {
  run: RunState;
  onCommand: Command;
  onFocusLine: () => void;
}) {
  const [tab, setTab] = useState<TabId>('servers');
  const [hidden, setHidden] = useState(false);
  const target = run.connection?.target.ip ?? null;
  useEffect(() => setTab(target === null ? 'servers' : 'connection'), [target]);

  if (hidden) {
    return (
      <button
        type="button"
        aria-label="Show the panel"
        onClick={(event) => {
          setHidden(false);
          if (event.detail > 0) onFocusLine();
        }}
        className="w-6 shrink-0 border-l border-neutral-800 font-mono text-xs text-neutral-500 hover:bg-neutral-900 hover:text-emerald-300"
      >
        «
      </button>
    );
  }
  return (
    <aside
      aria-label="Panel"
      onClick={(event) => {
        if (event.detail > 0) onFocusLine();
      }}
      className="flex w-[26rem] shrink-0 flex-col border-l border-neutral-800 font-mono text-sm"
    >
      <div role="tablist" aria-label="Panels" className="flex border-b border-neutral-800">
        {TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            id={`tab-${t.id}`}
            aria-selected={tab === t.id}
            aria-controls="panel-body"
            onClick={() => setTab(t.id)}
            className={`px-3 py-2 text-xs tracking-wide uppercase ${
              tab === t.id
                ? 'border-b-2 border-emerald-400 text-emerald-300'
                : 'text-neutral-500 hover:text-neutral-300'
            }`}
          >
            {t.label}
          </button>
        ))}
        <button
          type="button"
          aria-label="Hide the panel"
          onClick={() => setHidden(true)}
          className="ml-auto px-3 text-xs text-neutral-500 hover:text-emerald-300"
        >
          »
        </button>
      </div>
      <div
        id="panel-body"
        role="tabpanel"
        aria-labelledby={`tab-${tab}`}
        className="min-h-0 flex-1 overflow-y-auto p-3"
      >
        {tab === 'servers' && <ServersPanel run={run} onCommand={onCommand} />}
        {tab === 'connection' && <ConnectionPanel run={run} onCommand={onCommand} />}
        {tab === 'files' && <FilesPanel run={run} onCommand={onCommand} />}
        {tab === 'log' && <LogPanel run={run} onCommand={onCommand} />}
      </div>
    </aside>
  );
}
