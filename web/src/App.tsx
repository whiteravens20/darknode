// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, api, type Line, type Registration } from './api';
import { useSounds } from './useSounds';
import { MapPane } from './panels/Map';
import { SidePanel, type TabId } from './panels/SidePanel';
import type { Command } from './panels/ui';
import { SignIn } from './SignIn';
import { type Bounds, Divider, useStoredShare } from './Split';
import { Terminal, type TerminalHandle } from './Terminal';
import { TopBar } from './TopBar';
import { useStream } from './useStream';

export function App() {
  const [username, setUsername] = useState<string | null>(null);
  const [registration, setRegistration] = useState<Registration>('open');
  const [ready, setReady] = useState(false);

  // On load, ask the server who we are: the session lives in a cookie the
  // page cannot read, so only the server can answer.
  useEffect(() => {
    void (async () => {
      try {
        const config = await api.config();
        setRegistration(config.registration);
      } catch {
        // An instance that cannot be reached still shows the sign-in page.
      }
      try {
        const { username: name } = await api.session();
        setUsername(name);
      } catch (e) {
        if (!(e instanceof ApiError)) throw e;
      } finally {
        setReady(true);
      }
    })();
  }, []);

  const signedOut = useCallback(() => setUsername(null), []);
  const stream = useStream(username !== null, signedOut);
  useSounds(stream.snapshot?.run ?? null, stream.alerts);

  if (!ready) return <div className="p-6 font-mono text-sm text-neutral-500">Loading…</div>;
  if (username === null) {
    return <SignIn registration={registration} onSignedIn={setUsername} />;
  }
  return <Desk username={username} stream={stream} onSignedOut={signedOut} />;
}

/** How far each border may move, as a share of the part of the page it divides. */
const SIDE: Bounds = { min: 0.3, max: 0.6 };
const MAP: Bounds = { min: 0.25, max: 0.7 };

/** The tabs about the network, which follow the connection. */
const NETWORK: ReadonlySet<TabId> = new Set<TabId>(['servers', 'connection', 'files', 'log']);

/**
 * Desk is the game's screen. During a run the panels take the left of it and
 * the map and the terminal share the right, the map above; the borders between
 * them are dragged, and kept. With no run there is only the terminal.
 *
 * A click in a panel or on the map runs through the terminal, as if it had
 * been typed. Which tab is up depends on who asked for the connection. One
 * asked for from the panels or the map brings the connection's tab up from
 * wherever the click was, as the next click is there. One that only arrives —
 * typed in the terminal, or cut by the server — moves the player from a tab
 * about the network alone: to the connection's when it opens, the servers'
 * when it closes; somebody reading the board or the shop is left there.
 */
function Desk({
  username,
  stream,
  onSignedOut,
}: {
  username: string;
  stream: ReturnType<typeof useStream>;
  onSignedOut: () => void;
}) {
  const { snapshot, status, alerts } = stream;
  const run = snapshot?.run ?? null;
  const terminal = useRef<TerminalHandle>(null);
  const send = useCallback((line: string) => terminal.current?.send(line), []);
  const ask = useCallback(
    (line: string): Promise<Line[]> => terminal.current?.ask(line) ?? Promise.resolve([]),
    [],
  );
  const focusLine = useCallback(() => terminal.current?.focus(), []);

  const [tab, setTab] = useState<TabId>('servers');
  const target = run?.connection?.target.ip ?? null;
  useEffect(() => {
    setTab((current) =>
      NETWORK.has(current) ? (target === null ? 'servers' : 'connection') : current,
    );
  }, [target]);
  const command: Command = useCallback(
    (line) => {
      if (/^connect\s/.test(line)) setTab('connection');
      send(line);
    },
    [send],
  );

  const [side, setSide] = useStoredShare('darknode.layout.side', 0.4, SIDE);
  const [mapShare, setMapShare] = useStoredShare('darknode.layout.map', 0.5, MAP);
  const across = useRef<HTMLDivElement>(null);
  const right = useRef<HTMLDivElement>(null);

  return (
    <div className="flex h-screen flex-col text-neutral-200">
      <TopBar username={username} snapshot={snapshot} status={status} />
      <div className="flex min-h-0 flex-1 p-2">
        <div ref={across} className="flex min-h-0 min-w-0 flex-1">
          {run && (
            <SidePanel
              run={run}
              tab={tab}
              onTab={setTab}
              onCommand={command}
              onAsk={ask}
              onFocusLine={focusLine}
              style={{ width: `${side * 100}%` }}
            />
          )}
          {run && (
            <Divider
              orientation="vertical"
              label="Border between the panels and the map"
              share={side}
              bounds={SIDE}
              onShare={setSide}
              box={across}
              onDone={focusLine}
            />
          )}
          <div ref={right} className="flex min-h-0 min-w-[24rem] flex-1 flex-col">
            {run && (
              <MapPane
                run={run}
                onCommand={command}
                onFocusLine={focusLine}
                style={{ height: `${mapShare * 100}%` }}
              />
            )}
            {run && (
              <Divider
                orientation="horizontal"
                label="Border between the map and the terminal"
                share={mapShare}
                bounds={MAP}
                onShare={setMapShare}
                box={right}
                onDone={focusLine}
              />
            )}
            <Terminal
              ref={terminal}
              onSignedOut={onSignedOut}
              alerts={alerts}
              run={run}
              ended={snapshot?.ended ?? null}
            />
          </div>
        </div>
      </div>
    </div>
  );
}
