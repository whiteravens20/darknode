// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, api, type Registration, type RunState } from './api';
import { formatWorldTime } from './format';
import { setSound, soundOn, watchSound } from './sound';
import { useSounds } from './useSounds';
import { SidePanel } from './panels/SidePanel';
import { dollars } from './panels/ui';
import { SignIn } from './SignIn';
import { Terminal, type TerminalHandle } from './Terminal';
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
  const { snapshot, status, alerts } = useStream(username !== null, signedOut);
  useSounds(snapshot?.run ?? null, alerts);
  // A click in a panel runs through the terminal, as if it had been typed.
  const terminal = useRef<TerminalHandle>(null);
  const send = useCallback((line: string) => terminal.current?.send(line), []);
  const ask = useCallback((line: string) => terminal.current?.ask(line) ?? Promise.resolve([]), []);
  const focusLine = useCallback(() => terminal.current?.focus(), []);

  if (!ready) return <div className="p-6 font-mono text-sm text-neutral-500">Loading…</div>;
  if (username === null) {
    return <SignIn registration={registration} onSignedIn={setUsername} />;
  }

  return (
    <div className="flex h-screen flex-col bg-neutral-950 text-neutral-200">
      <StatusBar username={username} snapshot={snapshot} status={status} />
      <div className="relative flex min-h-0 flex-1">
        <Terminal
          ref={terminal}
          onSignedOut={signedOut}
          alerts={alerts}
          run={snapshot?.run ?? null}
          ended={snapshot?.ended ?? null}
        />
        {snapshot?.run && (
          <SidePanel run={snapshot.run} onCommand={send} onAsk={ask} onFocusLine={focusLine} />
        )}
      </div>
    </div>
  );
}

/** SoundSwitch turns the game's sounds on and off; the choice is kept. */
function SoundSwitch() {
  const [on, setOn] = useState(soundOn());
  useEffect(() => watchSound(setOn), []);
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={() => setSound(!on)}
      className="ml-auto text-neutral-500 hover:text-emerald-300"
    >
      {on ? 'sound on' : 'sound off'}
    </button>
  );
}

function StatusBar({
  username,
  snapshot,
  status,
}: {
  username: string;
  snapshot: ReturnType<typeof useStream>['snapshot'];
  status: ReturnType<typeof useStream>['status'];
}) {
  const run = snapshot?.run;
  return (
    <header className="flex flex-wrap items-center gap-x-6 gap-y-1 border-b border-neutral-800 px-4 py-2 font-mono text-xs">
      <span className="font-semibold text-emerald-400">DarkNode</span>
      <span className="text-neutral-300">{username}</span>
      {snapshot && (
        <span title="World time" className="text-neutral-500">
          {formatWorldTime(snapshot.world_time)}
        </span>
      )}
      {run ? (
        <>
          <span title="Balance" className="text-neutral-300">
            {dollars(run.balance.clean)}
          </span>
          <span className="text-neutral-500">rep {run.reputation}</span>
          <span className="text-neutral-500">{run.known.length} links</span>
          <span title="Connection" className="text-amber-300">
            {connectionText(run.connection)}
          </span>
          {run.trace && (
            <span title="Trace" className="text-rose-400">
              {traceText(run.trace)}
            </span>
          )}
          {run.investigations && run.investigations.length > 0 && (
            <span title="Investigations" className="text-rose-300">
              {run.investigations.map(investigationText).join(' · ')}
            </span>
          )}
          {run.connection && run.connection.tools.length > 0 && (
            <span title="Running programs" className="text-neutral-400">
              {run.connection.tools
                .map((tool) => `${tool.name} ${Math.round(tool.progress * 100)}%`)
                .join(' · ')}
            </span>
          )}
        </>
      ) : (
        <span className="text-neutral-500">no run &mdash; type `run new`</span>
      )}
      <SoundSwitch />
      <span title={streamTitle(status)}>
        <span className={status === 'live' ? 'text-emerald-500' : 'text-amber-500'}>&#9679;</span>
      </span>
    </header>
  );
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
