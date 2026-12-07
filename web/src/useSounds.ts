// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useEffect, useRef } from 'react';
import type { AlertDelta, RunState } from './api';
import { sound } from './sound';

/** opened is how many layers of the connection stand open. */
function opened(run: RunState): number {
  return run.connection?.layers.filter((layer) => layer.open).length ?? 0;
}

/**
 * step is how far the trace has come, in the steps the player is told it:
 * quarters without the TraceMeter, tenths with it.
 */
function step(run: RunState): number {
  if (!run.trace) return -1;
  return Math.floor(run.trace.progress * (run.trace.exact ? 10 : 4));
}

/**
 * useSounds makes the game heard: the keys and the buttons, the news the game
 * sends of its own accord — bad news falls, good news rises — the work a
 * program finishes and a contract paid, and a trace coming closer.
 */
export function useSounds(run: RunState | null, alerts: AlertDelta[]): void {
  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      if (!(event.target instanceof HTMLInputElement)) return;
      if (event.key.length === 1 || event.key === 'Backspace' || event.key === 'Enter') sound.key();
    };
    const click = (event: MouseEvent) => {
      if (event.target instanceof Element && event.target.closest('button, [role="button"]')) {
        sound.click();
      }
    };
    document.addEventListener('keydown', key);
    document.addEventListener('click', click);
    return () => {
      document.removeEventListener('keydown', key);
      document.removeEventListener('click', click);
    };
  }, []);

  // The news the game sends: an error is bad news, anything else good.
  const heard = useRef(0);
  useEffect(() => {
    const fresh = alerts.filter((a) => a.seq > heard.current);
    if (fresh.length === 0) return;
    heard.current = fresh[fresh.length - 1]?.seq ?? heard.current;
    if (fresh.some((a) => a.kind === 'error')) sound.bad();
    else if (fresh.some((a) => a.kind === 'ok')) sound.good();
  }, [alerts]);

  // What the run says has changed since it was last heard.
  const before = useRef<RunState | null>(null);
  useEffect(() => {
    const was = before.current;
    before.current = run;
    if (!was || !run) return;
    const same =
      run.connection && was.connection && run.connection.target.ip === was.connection.target.ip;
    const won =
      same && (opened(run) > opened(was) || (run.connection?.root && !was.connection?.root));
    if (won || run.reputation > was.reputation) sound.good();
    if (run.trace && step(run) > step(was)) sound.trace(run.trace.progress);
  }, [run]);
}
