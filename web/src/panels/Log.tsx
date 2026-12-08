// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { RunState, Software } from '../api';
import { formatWorldTime } from '../format';
import { type Command, Heading, Note, PanelButton } from './ui';

/**
 * LogPanel is what `log` shows: the lines this run left on the server the
 * player is on, which only root lets them read, and the program that clears
 * them.
 */
export function LogPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const connection = run.connection;
  if (connection === null) return <Note>Not connected.</Note>;
  const target = run.target;
  if (target === null || target.ip !== connection.target.ip) {
    return <Note>The connection is still coming up.</Note>;
  }
  if (target.log === null)
    return <Note>Not without root here. The log is not yours to read yet.</Note>;

  const wiper = newest(run.software, 'log_wiper');
  const standing = target.log.some((line) => line.state === 'stands');
  return (
    <section aria-labelledby="log-heading" className="space-y-2">
      <Heading id="log-heading">Your lines in the log of {connection.target.name}</Heading>
      {target.log.length === 0 ? (
        <Note>Nothing of yours in this log.</Note>
      ) : (
        <table className="w-full text-left text-xs">
          <thead className="text-neutral-500">
            <tr>
              <th className="pr-2 font-normal">When</th>
              <th className="pr-2 font-normal">What</th>
              <th className="pr-2 font-normal">From</th>
              <th className="font-normal">State</th>
            </tr>
          </thead>
          <tbody>
            {target.log.map((line, i) => (
              <tr key={i} className="whitespace-nowrap">
                {/* The month, the day and the time: the year is the same for the
                    whole of a run, and the terminal's `log` gives it all. */}
                <td className="pr-2 text-neutral-500" title={formatWorldTime(line.when)}>
                  {formatWorldTime(line.when).slice(5)}
                </td>
                <td className="pr-2">{line.state === 'deleted' ? '—' : line.action}</td>
                <td className="pr-2 text-neutral-400">
                  {line.state === 'deleted' ? '—' : line.from}
                </td>
                <td
                  className={
                    line.state === 'stands'
                      ? 'text-amber-300'
                      : line.state === 'deleted'
                        ? 'text-neutral-400'
                        : 'text-emerald-400'
                  }
                >
                  {line.state === 'stands'
                    ? 'stands'
                    : line.state === 'deleted'
                      ? 'entry deleted'
                      : 'looks ordinary'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="text-xs text-neutral-500">These lines are the only evidence you were here.</p>
      {standing &&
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

/** newest is the newest version of a program on the gateway, if there is one. */
function newest(software: Software[], id: string): Software | undefined {
  return software
    .filter((s) => s.id === id)
    .reduce<Software | undefined>(
      (best, s) => (best && best.version >= s.version ? best : s),
      undefined,
    );
}
