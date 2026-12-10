// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { Fragment, useState } from 'react';
import { flushSync } from 'react-dom';
import type { LogLine, RunState, Software } from '../api';
import { formatWorldTime } from '../format';
import { Icon } from '../icons/Icon';
import { type Command, Heading, Note, PanelButton } from './ui';

/**
 * LogPanel is what `log` shows: the log of the server the player is on, which
 * only root lets them read — the lines this run left there, and somebody
 * else's before them — with the program that clears the player's own lines
 * and the one that changes where a line says it came from.
 */
export function LogPanel({
  run,
  onCommand,
  onFocusLine,
}: {
  run: RunState;
  onCommand: Command;
  onFocusLine: () => void;
}) {
  const connection = run.connection;
  if (connection === null) return <Note>Not connected.</Note>;
  const target = run.target;
  if (target === null || target.ip !== connection.target.ip) {
    return <Note>The connection is still coming up.</Note>;
  }
  if (target.log === null)
    return <Note>Access denied: you are logged in as a guest. Get root first.</Note>;
  // A form left open on one server is not carried to the next.
  return (
    <LogOf
      key={target.ip}
      name={connection.target.name}
      log={target.log}
      software={run.software}
      onCommand={onCommand}
      onFocusLine={onFocusLine}
    />
  );
}

/** LogOf is the log of one server, and the line being edited in it, if any. */
function LogOf({
  name,
  log,
  software,
  onCommand,
  onFocusLine,
}: {
  name: string;
  log: LogLine[];
  software: Software[];
  onCommand: Command;
  onFocusLine: () => void;
}) {
  // The line being edited and the address typed for it.
  const [editing, setEditing] = useState<{ line: LogLine; to: string } | null>(null);
  const wiper = newest(software, 'log_wiper');
  const editor = newest(software, 'log_editor');
  const yoursStanding = log.some((line) => line.yours && line.state === 'stands');
  const others = log.some((line) => !line.yours);

  // The command goes as typed, and is answered in the terminal like any
  // other the panel sends; the form closes, and the keyboard goes back to the
  // command line.
  const save = () => {
    if (editing === null || !worthSending(editing.line, editing.to)) return;
    const line = `log edit ${editing.line.number} ${editing.to.trim()}`;
    flushSync(() => setEditing(null));
    onCommand(line);
  };
  const cancel = () => {
    flushSync(() => setEditing(null));
    onFocusLine();
  };

  return (
    <section aria-labelledby="log-heading" className="@container space-y-2">
      <Heading id="log-heading">The log of {name}</Heading>
      {log.length === 0 ? (
        <Note>Nothing in this log.</Note>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="text-neutral-500">
              <tr>
                <th className="pr-2 font-normal">#</th>
                <th className="pr-2 font-normal">When</th>
                <th className="pr-2 font-normal">What</th>
                <th className="pr-2 font-normal">From</th>
                <th className="font-normal @max-sm:hidden">State</th>
              </tr>
            </thead>
            <tbody>
              {log.map((line) => (
                <Fragment key={line.number}>
                  <tr className="whitespace-nowrap">
                    <td className="pr-2 text-neutral-500">{line.number}</td>
                    {/* The month, the day and the time: the year is the same for
                        the whole of a run, and the terminal's `log` gives it all. */}
                    {/* In a narrow panel the day goes over the time. */}
                    <td
                      className="pr-2 text-neutral-500 @max-sm:whitespace-normal"
                      title={formatWorldTime(line.when)}
                    >
                      {formatWorldTime(line.when).slice(5)}
                    </td>
                    <td className="pr-2">{line.state === 'deleted' ? '—' : line.action}</td>
                    <td className="pr-2 text-neutral-400">
                      {line.state === 'deleted' ? (
                        '—'
                      ) : editor && line.state === 'stands' ? (
                        // Where a line says it came from is what the LogEditor
                        // changes, so the address is the button that opens it.
                        <button
                          type="button"
                          aria-expanded={editing?.line.number === line.number}
                          onClick={() => setEditing({ line, to: line.from })}
                          className="inline-flex items-center gap-1 rounded-sm text-sky-300 underline decoration-sky-300/40 decoration-dotted underline-offset-2 hover:text-sky-200 hover:decoration-sky-200 focus-visible:outline-2 focus-visible:outline-sky-400"
                        >
                          <span className="sr-only">Edit line {line.number}: </span>
                          {line.from}
                          <Icon name="pencil" className="size-3" />
                        </button>
                      ) : (
                        line.from
                      )}
                      {/* In a narrow panel what a line has become goes under
                          where it came from, rather than push the table out
                          of the panel. */}
                      <div className="whitespace-normal @sm:hidden">
                        <State line={line} />
                      </div>
                    </td>
                    <td className="whitespace-normal @max-sm:hidden">
                      <State line={line} />
                    </td>
                  </tr>
                  {editor && editing?.line.number === line.number && (
                    <tr>
                      <td colSpan={5} className="pt-1 pb-2">
                        {/* The form fills the row without widening the columns
                            above it: none of its own width counts. */}
                        <form
                          className="flex w-0 min-w-full flex-wrap items-center gap-2"
                          onSubmit={(event) => {
                            event.preventDefault();
                            save();
                          }}
                        >
                          <label htmlFor="log-edit-to" className="text-neutral-400">
                            Line {line.number} to say it came from
                          </label>
                          <input
                            id="log-edit-to"
                            value={editing.to}
                            onChange={(event) => {
                              const to = event.target.value;
                              setEditing((e) => (e === null ? e : { ...e, to }));
                            }}
                            onKeyDown={(event) => {
                              if (event.key === 'Escape') {
                                event.preventDefault();
                                cancel();
                              }
                            }}
                            // The address the line gives now is picked when the
                            // form opens, so what is typed takes its place.
                            onFocus={(event) => event.currentTarget.select()}
                            autoFocus
                            maxLength={15}
                            inputMode="decimal"
                            autoComplete="off"
                            spellCheck={false}
                            className="w-32 border border-neutral-700 bg-neutral-950 px-1 text-sky-300 focus:border-sky-500 focus:outline-none"
                          />
                          <PanelButton type="submit" disabled={!worthSending(line, editing.to)}>
                            Run {editor.name} v{editor.version}
                          </PanelButton>
                          <PanelButton onClick={cancel}>Cancel</PanelButton>
                        </form>
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="text-xs text-neutral-500">
        Your lines are the only evidence you were here.
        {others && " The rest are somebody else's."}
      </p>
      {yoursStanding &&
        (wiper ? (
          <PanelButton onClick={() => onCommand('log wipe')}>
            Wipe it with {wiper.name} v{wiper.version}
          </PanelButton>
        ) : (
          <Note>There is no LogWiper on your gateway.</Note>
        ))}
    </section>
  );
}

/** State is what a line has become, and whose it is. */
function State({ line }: { line: LogLine }) {
  const [said, colour] = !line.yours
    ? ['not yours', 'text-neutral-500']
    : line.state === 'stands'
      ? ['stands', 'text-amber-300']
      : line.state === 'deleted'
        ? ['entry deleted', 'text-neutral-400']
        : ['looks ordinary', 'text-emerald-400'];
  return (
    <span className={colour}>
      {said}
      {line.edited && <span className="text-rose-300">, edited</span>}
    </span>
  );
}

/**
 * worthSending says whether an address typed for a line is one to send: four
 * numbers from 0 to 255, written the way the server reads them, and not the
 * one the line gives already. What the LogEditor may do is the server's to say.
 */
function worthSending(line: LogLine, to: string): boolean {
  const address = to.trim();
  return ADDRESS.test(address) && address !== line.from;
}

const OCTET = '(25[0-5]|2[0-4]\\d|1\\d\\d|[1-9]?\\d)';
const ADDRESS = new RegExp(`^${OCTET}(\\.${OCTET}){3}$`);

/** newest is the newest version of a program on the gateway, if there is one. */
function newest(software: Software[], id: string): Software | undefined {
  return software
    .filter((s) => s.id === id)
    .reduce<Software | undefined>(
      (best, s) => (best && best.version >= s.version ? best : s),
      undefined,
    );
}
