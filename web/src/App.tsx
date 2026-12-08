// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, api, type Registration } from './api';
import { useSounds } from './useSounds';
import { SidePanel } from './panels/SidePanel';
import { SignIn } from './SignIn';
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
      <TopBar username={username} snapshot={snapshot} status={status} />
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
