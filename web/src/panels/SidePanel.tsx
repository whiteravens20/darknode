// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useCallback, useEffect, useRef, useState } from 'react';
import type { RunState } from '../api';
import { BankPanel } from './Bank';
import { ConnectionPanel } from './Connection';
import { ContractsPanel } from './Contracts';
import { FilesPanel } from './Files';
import { GatewayPanel } from './Gateway';
import { LogPanel } from './Log';
import { MapPanel } from './Map';
import { ProgramsPanel } from './Programs';
import { ServersPanel } from './Servers';
import type { Ask, Command } from './ui';

const TABS = [
  { id: 'servers', label: 'Servers' },
  { id: 'map', label: 'Map' },
  { id: 'connection', label: 'Connection' },
  { id: 'files', label: 'Files' },
  { id: 'log', label: 'Log' },
  { id: 'contracts', label: 'Contracts' },
  { id: 'bank', label: 'Bank' },
  { id: 'programs', label: 'Programs' },
  { id: 'gateway', label: 'Gateway' },
] as const;

type TabId = (typeof TABS)[number]['id'];

/** The tabs about the network, which follow the connection. */
const NETWORK: ReadonlySet<TabId> = new Set<TabId>([
  'servers',
  'map',
  'connection',
  'files',
  'log',
]);

/**
 * SidePanel holds the panels beside the terminal, one tab at a time, and can
 * be put away, for a table wider than the terminal beside it.
 *
 * Which tab follows the connection depends on who asked for it. A connection
 * asked for from the panel brings its tab up from wherever the click was, as
 * the next click is there. One that only arrives — typed in the terminal, or
 * cut by the server — moves the player from a tab about the network alone:
 * the connection's when it opens, the servers' when it closes; somebody
 * reading the board or the shop is left there.
 *
 * A click in the panel gives the keyboard back to the command line, as a click
 * on the terminal does, even one that sends nothing: after picking a tab, the
 * next thing typed is a command. A button pressed from the keyboard keeps it,
 * so that the panel can still be walked with Tab.
 */
export function SidePanel({
  run,
  onCommand,
  onAsk,
  onFocusLine,
}: {
  run: RunState;
  onCommand: Command;
  onAsk: Ask;
  onFocusLine: () => void;
}) {
  const [tab, setTab] = useState<TabId>('servers');
  const [hidden, setHidden] = useState(false);
  // The map can be spread over the terminal, and only the map: picking
  // another tab folds it back.
  const [wideMap, setWideMap] = useState(false);
  const wide = wideMap && tab === 'map';
  // What the click that is bubbling up should see: the click that spreads
  // the map reaches the panel before the panel has drawn it spread.
  const spreadNow = useRef(wide);
  spreadNow.current = wide;
  const spread = useCallback(
    (on: boolean) => {
      spreadNow.current = on;
      setWideMap(on);
      if (!on) onFocusLine();
    },
    [onFocusLine],
  );
  useEffect(() => {
    if (!wide) return;
    const key = (event: KeyboardEvent) => {
      if (event.key === 'Escape') spread(false);
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, [wide, spread]);
  const target = run.connection?.target.ip ?? null;
  useEffect(() => {
    setTab((current) =>
      NETWORK.has(current) ? (target === null ? 'servers' : 'connection') : current,
    );
  }, [target]);

  const command: Command = (line) => {
    if (/^connect\s/.test(line)) setTab('connection');
    onCommand(line);
  };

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
        // Spread over the terminal, the map keeps the keyboard: the command
        // line is out of sight under it.
        if (event.detail > 0 && !spreadNow.current) onFocusLine();
      }}
      className={
        wide
          ? 'absolute inset-0 z-30 flex flex-col bg-neutral-950 font-mono text-sm'
          : 'flex w-[26rem] shrink-0 flex-col border-l border-neutral-800 font-mono text-sm'
      }
    >
      <div
        role="tablist"
        aria-label="Panels"
        className="flex flex-wrap border-b border-neutral-800"
      >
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
        {tab === 'servers' && <ServersPanel run={run} onCommand={command} />}
        {tab === 'map' && <MapPanel run={run} onCommand={command} wide={wide} onSpread={spread} />}
        {tab === 'connection' && <ConnectionPanel run={run} onCommand={command} />}
        {tab === 'files' && (
          <FilesPanel run={run} onCommand={command} onAsk={onAsk} onFocusLine={onFocusLine} />
        )}
        {tab === 'log' && <LogPanel run={run} onCommand={command} />}
        {tab === 'contracts' && <ContractsPanel run={run} onCommand={command} />}
        {tab === 'bank' && <BankPanel run={run} />}
        {tab === 'programs' && <ProgramsPanel run={run} onCommand={command} />}
        {tab === 'gateway' && <GatewayPanel run={run} onCommand={command} />}
      </div>
    </aside>
  );
}
