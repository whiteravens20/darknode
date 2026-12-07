// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useEffect, useRef, useState } from 'react';
import { ApiError, api, type AlertDelta, type Line } from './api';

const WELCOME: Line[] = [
  { text: 'DarkNode', kind: 'head' },
  { text: '`help` lists the commands, `about` the licence.', kind: 'dim' },
  { text: 'New here? `run new`, then read the handbook: `connect 10.0.0.2`.', kind: 'dim' },
  { text: '' },
];

const kindClass: Record<string, string> = {
  head: 'text-emerald-300 font-semibold',
  dim: 'text-neutral-500',
  ok: 'text-emerald-400',
  error: 'text-rose-400',
};

/** Commands the terminal answers itself, without asking the server. */
const CLIENT_COMMANDS = new Set(['clear', 'history', 'logout']);

export function Terminal({
  onSignedOut,
  alerts,
}: {
  onSignedOut: () => void;
  alerts: AlertDelta[];
}) {
  const [lines, setLines] = useState<Line[]>(WELCOME);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState<string[]>([]);
  const [historyAt, setHistoryAt] = useState<number | null>(null);
  const bottom = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);

  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' });
  }, [lines]);

  // The game says things without being asked — an administrator closing a
  // layer, a connection cut. Each one is printed once, in the order it came.
  const printed = useRef(0);
  useEffect(() => {
    const fresh = alerts.filter((a) => a.seq > printed.current);
    if (fresh.length === 0) return;
    printed.current = fresh[fresh.length - 1]?.seq ?? printed.current;
    setLines((all) => [
      ...all,
      ...fresh.map((a): Line => (a.kind ? { text: a.text, kind: a.kind } : { text: a.text })),
      { text: '' },
    ]);
  }, [alerts]);

  const print = (more: Line[]) => setLines((all) => [...all, ...more]);

  // A line sent while another is still being answered waits here, and the
  // lines go in the order they were typed: none is lost for having been typed
  // quickly.
  const queue = useRef<string[]>([]);
  const running = useRef(false);

  async function submit(raw: string) {
    const line = raw.trim();
    setInput('');
    setHistoryAt(null);
    if (line === '') return;
    setHistory((h) => (h[h.length - 1] === line ? h : [...h, line]));
    queue.current.push(line);
    if (running.current) return;
    running.current = true;
    setBusy(true);
    try {
      for (let next = queue.current.shift(); next !== undefined; next = queue.current.shift()) {
        if (!(await run(next))) {
          queue.current = [];
          break;
        }
      }
    } finally {
      running.current = false;
      setBusy(false);
      field.current?.focus();
    }
  }

  /**
   * run prints one line and carries it out. It reports false once the session
   * is over, so that nothing typed after it is sent.
   */
  async function run(line: string): Promise<boolean> {
    print([{ text: `> ${line}` }]);

    const word = line.split(/\s+/)[0]?.toLowerCase() ?? '';
    if (CLIENT_COMMANDS.has(word)) {
      await clientCommand(word);
      return word !== 'logout';
    }

    try {
      // Each command carries an id of its own, so a request the browser has
      // to repeat cannot run the line twice.
      const { lines: out } = await api.command(line, crypto.randomUUID());
      print([...out, { text: '' }]);
      return true;
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        onSignedOut();
        return false;
      }
      print([
        { text: e instanceof Error ? e.message : 'Something went wrong.', kind: 'error' },
        { text: '' },
      ]);
      return true;
    }
  }

  async function clientCommand(word: string) {
    switch (word) {
      case 'clear':
        setLines([]);
        return;
      case 'history':
        print([
          ...history.map((h, i) => ({ text: `  ${String(i + 1).padStart(3)}  ${h}` })),
          { text: '' },
        ]);
        return;
      case 'logout':
        try {
          await api.logout();
        } finally {
          onSignedOut();
        }
    }
  }

  function onKeyDown(event: React.KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      event.preventDefault();
      if (history.length === 0) return;
      const next =
        event.key === 'ArrowUp'
          ? Math.max(0, (historyAt ?? history.length) - 1)
          : Math.min(history.length, (historyAt ?? history.length) + 1);
      setHistoryAt(next);
      setInput(next === history.length ? '' : (history[next] ?? ''));
    }
  }

  return (
    <div
      className="flex min-h-0 flex-1 cursor-text flex-col bg-neutral-950 p-4 font-mono text-sm"
      onClick={() => {
        // A click brings the keyboard back to the command line, but not the
        // one that ends a selection: that would throw the selected text away
        // before it could be copied.
        if (window.getSelection()?.isCollapsed ?? true) field.current?.focus();
      }}
    >
      <div className="min-h-0 flex-1 overflow-y-auto">
        {lines.map((line, i) => (
          <div
            key={i}
            className={`whitespace-pre-wrap break-words ${kindClass[line.kind ?? ''] ?? 'text-neutral-200'}`}
          >
            {line.text || ' '}
          </div>
        ))}
        <div ref={bottom} />
      </div>
      <form
        className="mt-2 flex items-center gap-2 border-t border-neutral-800 pt-2"
        onSubmit={(e) => {
          e.preventDefault();
          void submit(input);
        }}
      >
        <span aria-hidden className="text-emerald-400">
          &gt;
        </span>
        {/* Never disabled while a command runs: a disabled field loses the
            keyboard, and the player would have to click back into it. A line
            sent meanwhile waits its turn instead. */}
        <input
          ref={field}
          autoFocus
          aria-label="Command"
          aria-busy={busy}
          className={`flex-1 bg-transparent text-neutral-100 caret-emerald-400 outline-none ${busy ? 'opacity-50' : ''}`}
          value={input}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={onKeyDown}
        />
      </form>
    </div>
  );
}
