// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useEffect, useImperativeHandle, useRef, useState, type Ref } from 'react';
import {
  ApiError,
  api,
  type AlertDelta,
  type CommandInfo,
  type EndedState,
  type Line,
  type RunState,
} from './api';
import { CLIENT_COMMANDS, complete, hint } from './complete';
import { Icon } from './icons/Icon';
import { RunOver } from './RunOver';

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
  field: 'text-sky-300',
  total: 'text-sky-200 font-semibold',
};

/** Commands the terminal answers itself, without asking the server. */
const LOCAL = new Set(CLIENT_COMMANDS.map((c) => c.name));

/** Queued is a line waiting its turn, and whoever waits for its answer. */
interface Queued {
  line: string;
  /** toPanel says the answer is shown in a panel, not printed here. */
  toPanel: boolean;
  answered: (lines: Line[]) => void;
}

/** TerminalHandle is what the rest of the page may ask of the terminal. */
export interface TerminalHandle {
  /** send runs a line as if it had been typed, for a click elsewhere on the page. */
  send: (line: string) => void;
  /**
   * ask runs a line for a panel that shows the answer itself: the line is
   * printed and kept like any other, the answer goes to the panel, and only a
   * refusal is printed here as well.
   */
  ask: (line: string) => Promise<Line[]>;
  /**
   * focus brings the keyboard back to the command line, for a click elsewhere
   * that sends nothing. A selection on the page is left alone, so that it can
   * still be copied.
   */
  focus: () => void;
}

export function Terminal({
  ref,
  onSignedOut,
  alerts,
  run: state,
  ended,
}: {
  ref?: Ref<TerminalHandle>;
  onSignedOut: () => void;
  alerts: AlertDelta[];
  run: RunState | null;
  /** ended is how the last run ended, shown while there is no run to play. */
  ended: EndedState | null;
}) {
  const [lines, setLines] = useState<Line[]>(WELCOME);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState<string[]>([]);
  const [historyAt, setHistoryAt] = useState<number | null>(null);
  const [commands, setCommands] = useState<CommandInfo[]>([]);
  const [options, setOptions] = useState<string[]>([]);
  const screen = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);

  // How each command is written and what it needs, for completing a line and
  // hinting at it. Without the list the terminal still works, only unhelped.
  useEffect(() => {
    void api
      .commands()
      .then(setCommands)
      .catch(() => {});
  }, []);

  // The newest line stays in sight: after every line printed, and when the
  // screen of a run that is over appears above the lines and takes some of
  // their room — it comes right after the news of the ending, which it would
  // otherwise push out of view. Only the lines scroll: the rest of the page
  // stays where it is.
  const over = state === null ? ended : null;
  useEffect(() => {
    const box = screen.current;
    if (box) box.scrollTop = box.scrollHeight;
  }, [lines, over]);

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
  const queue = useRef<Queued[]>([]);
  const running = useRef(false);

  function submit(raw: string) {
    const line = raw.trim();
    setInput('');
    setOptions([]);
    setHistoryAt(null);
    if (line === '') return;
    void enqueue(line, false);
  }

  /**
   * send runs a line for a click elsewhere on the page the way a typed one
   * runs: printed, kept in the history, answered in its turn. What is being
   * typed stays in the command line, and the keyboard goes back to it at once,
   * so the next key pressed is not taken by the button that was clicked.
   */
  function send(line: string) {
    takeKeyboard();
    void enqueue(line, false);
  }
  function ask(line: string): Promise<Line[]> {
    takeKeyboard();
    return enqueue(line, true);
  }
  useImperativeHandle(ref, () => ({
    send,
    ask,
    focus: () => {
      if (window.getSelection()?.isCollapsed ?? true) takeKeyboard();
    },
  }));

  /**
   * takeKeyboard brings the keyboard to the command line, unless another field
   * of a form on the page has it: what is being typed or picked there is not
   * taken from it by a click beside it or by a command that comes back
   * meanwhile.
   */
  function takeKeyboard() {
    const active = document.activeElement;
    const filling =
      active !== field.current &&
      (active instanceof HTMLInputElement ||
        active instanceof HTMLTextAreaElement ||
        active instanceof HTMLSelectElement);
    if (!filling) field.current?.focus();
  }

  function enqueue(line: string, toPanel: boolean): Promise<Line[]> {
    setHistory((h) => (h[h.length - 1] === line ? h : [...h, line]));
    return new Promise((answered) => {
      queue.current.push({ line, toPanel, answered });
      if (!running.current) void drain();
    });
  }

  async function drain() {
    running.current = true;
    setBusy(true);
    try {
      for (let next = queue.current.shift(); next !== undefined; next = queue.current.shift()) {
        const { go, lines: answer } = await run(next.line, next.toPanel);
        next.answered(answer);
        if (!go) {
          for (const left of queue.current) left.answered([]);
          queue.current = [];
          break;
        }
      }
    } finally {
      running.current = false;
      setBusy(false);
      takeKeyboard();
    }
  }

  /**
   * run prints one line, carries it out and hands back the answer. It reports
   * go false once the session is over, so that nothing typed after it is sent.
   * An answer meant for a panel is shown there, and only a refusal is printed
   * here as well.
   */
  async function run(line: string, toPanel: boolean): Promise<{ go: boolean; lines: Line[] }> {
    print([{ text: `> ${line}` }]);

    const word = line.split(/\s+/)[0]?.toLowerCase() ?? '';
    if (LOCAL.has(word)) {
      await clientCommand(word);
      return { go: word !== 'logout', lines: [] };
    }

    try {
      // Each command carries an id of its own, so a request the browser has
      // to repeat cannot run the line twice.
      const { lines: out } = await api.command(line, crypto.randomUUID());
      const refused = out.some((l) => l.kind === 'error');
      if (toPanel && !refused) {
        print([{ text: '  Shown in the panel.', kind: 'dim' }, { text: '' }]);
      } else if (/^run\s+new$/i.test(line) && !refused) {
        // A new run starts on a clean screen: what the last one printed is
        // not this one's business. The history of what was typed stays.
        setLines([{ text: `> ${line}` }, ...out, { text: '' }]);
      } else {
        print([...out, { text: '' }]);
      }
      return { go: true, lines: out };
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        onSignedOut();
        return { go: false, lines: [] };
      }
      const said: Line = {
        text: e instanceof Error ? e.message : 'Something went wrong.',
        kind: 'error',
      };
      print([said, { text: '' }]);
      return { go: true, lines: [said] };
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
    if (event.key === 'Tab') {
      // Tab finishes the word, and never takes the keyboard out of the line.
      event.preventDefault();
      const done = complete(input, commands, state);
      setInput(done.line);
      setOptions(done.options);
      return;
    }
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
      className="flex min-h-[11rem] min-w-0 flex-1 cursor-text flex-col overflow-hidden rounded-xl border border-white/[0.06] bg-black/40 font-mono text-sm"
      onClick={() => {
        // A click brings the keyboard back to the command line, but not the
        // one that ends a selection: that would throw the selected text away
        // before it could be copied.
        if (window.getSelection()?.isCollapsed ?? true) field.current?.focus();
      }}
    >
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-white/5 px-3 font-sans text-neutral-400">
        <Icon name="terminal-2" />
        <h2 className="text-xs font-semibold tracking-wide text-neutral-300">Terminal</h2>
      </div>
      <div className="flex min-h-0 flex-1 flex-col p-3">
        {over && <RunOver ended={over} onNewRun={() => send('run new')} />}
        <div ref={screen} className="min-h-0 flex-1 overflow-y-auto">
          {lines.map((line, i) => (
            <div
              key={i}
              className={`whitespace-pre-wrap break-words ${kindClass[line.kind ?? ''] ?? 'text-neutral-200'}`}
            >
              {line.text || ' '}
            </div>
          ))}
        </div>
        <form
          className="mt-2 flex items-center gap-2 border-t border-white/5 pt-2"
          onSubmit={(e) => {
            e.preventDefault();
            submit(input);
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
            onChange={(e) => {
              setInput(e.target.value);
              setOptions([]);
            }}
            onKeyDown={onKeyDown}
            aria-describedby="command-hint"
          />
        </form>
        <p
          id="command-hint"
          className="mt-1 h-4 overflow-hidden pl-4 text-xs text-ellipsis whitespace-pre text-neutral-500"
        >
          {options.length > 0 ? (
            options.join('   ')
          ) : (
            <HintText {...hint(input, commands, state)} />
          )}
        </p>
      </div>
    </div>
  );
}

/** HintText is the usage line, with what is missing in the colour of a warning. */
function HintText({ usage, needs }: { usage: string; needs: string }) {
  return (
    <>
      {usage}
      {needs !== '' && <span className="text-amber-300">{` · ${needs}`}</span>}
    </>
  );
}
