// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { Connection, CriminalRecords, RunState, Trace } from '../api';
import { BreakInDiagram } from './BreakIn';
import { WorkAnimation } from './Work';
import { Bar, type Command, Heading, PanelButton } from './ui';

/**
 * ConnectionPanel is the live connection: the way in as a diagram, whose
 * layers are the buttons that set their programs to work, the programs at
 * work, a copy coming down the line, the trace, and with root the services
 * to stop and the criminal records to clear. Every button sends the command
 * a player would type.
 */
export function ConnectionPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const connection = run.connection;
  if (connection === null) {
    return (
      <div className="space-y-4">
        <section aria-labelledby="connection-heading">
          <Heading id="connection-heading">Connection</Heading>
          <p className="text-neutral-300">Not connected.</p>
          <p className="text-xs text-neutral-500">
            Pick a server under Servers, or type `connect &lt;ip&gt;`.
          </p>
        </section>
        {run.trace && <TraceSection trace={run.trace} />}
      </div>
    );
  }
  // What the server holds is the target's, once it is the server the
  // player is on.
  const target = run.target;
  const records = target !== null && target.ip === connection.target.ip ? target.records : null;

  return (
    <div className="space-y-4">
      <section aria-labelledby="connection-heading">
        <Heading id="connection-heading">Connection</Heading>
        <p className="text-neutral-100">{connection.target.name}</p>
        <p className="text-xs text-neutral-500">{connection.target.ip}</p>
        {connection.public && (
          <p className="text-xs text-neutral-500">
            What it publishes is open to read, and nothing here traces you. What it keeps to itself
            is behind root.
          </p>
        )}
      </section>

      <BreakInDiagram run={run} connection={connection} onCommand={onCommand} />

      {connection.tools.length > 0 && (
        <section aria-labelledby="tools-heading">
          <Heading id="tools-heading">At work</Heading>
          <ul className="space-y-2">
            {connection.tools.map((tool) => (
              <li key={tool.id}>
                <div className="flex items-baseline justify-between gap-2">
                  <span>
                    {/* A key loading is no program, and has no version. */}
                    {tool.version > 0 ? `${tool.name} v${tool.version}` : tool.name}
                  </span>
                  <span className="text-xs text-neutral-400">
                    {Math.round(tool.progress * 100)}% · {tool.left_seconds.toFixed(1)} s left
                  </span>
                </div>
                <WorkAnimation tool={tool} />
                <div className="mt-1">
                  <PanelButton onClick={() => onCommand(`stop ${tool.id}`)}>Stop</PanelButton>
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}

      {connection.transfer && (
        <section aria-labelledby="transfer-heading">
          <Heading id="transfer-heading">Coming down</Heading>
          <p>
            {connection.transfer.path}{' '}
            <span className="text-xs text-neutral-400">
              {connection.transfer.size_mb} MB · {connection.transfer.left_seconds.toFixed(1)} s
              left
            </span>
          </p>
        </section>
      )}

      {run.trace && <TraceSection trace={run.trace} />}

      {connection.services && connection.services.length > 0 && (
        <Services services={connection.services} onCommand={onCommand} />
      )}

      {records && <Records records={records} onCommand={onCommand} />}

      <PanelButton onClick={() => onCommand('disconnect')}>Disconnect</PanelButton>
    </div>
  );
}

/**
 * Services are what runs on the server, for a player with root there to
 * stop: each kill takes the processor's time while the trace runs, a
 * watchdog starts again what is stopped while it runs, and the server goes
 * down with its last service, for an hour, and the connection with it.
 */
function Services({
  services,
  onCommand,
}: {
  services: NonNullable<Connection['services']>;
  onCommand: Command;
}) {
  return (
    <section aria-labelledby="services-heading">
      <Heading id="services-heading">Services</Heading>
      <ul className="divide-y divide-neutral-900">
        {services.map((s) => (
          <li key={s.name} className="flex items-center justify-between gap-2 py-1.5">
            <span
              className={
                s.state === 'stopped' ? 'text-neutral-500 line-through' : 'text-neutral-100'
              }
            >
              {s.name}
            </span>
            <span className="flex shrink-0 items-center gap-2 text-xs">
              {s.state === 'running' ? (
                <PanelButton tone="danger" onClick={() => onCommand(`kill ${s.name}`)}>
                  Kill
                </PanelButton>
              ) : (
                <span className={s.state === 'stopping' ? 'text-amber-300' : 'text-neutral-500'}>
                  {s.state}
                </span>
              )}
            </span>
          </li>
        ))}
      </ul>
      <p className="mt-1 text-xs text-neutral-500">
        A watchdog starts again what you stop while it runs. The server goes down with the last
        service, for an hour, and your connection with it.
      </p>
    </section>
  );
}

/**
 * TraceSection is how far the trace has come, as the server reported it:
 * without the TraceMeter that is a quarter it has passed, and nothing more.
 */
function TraceSection({ trace }: { trace: Trace }) {
  const percent = Math.round(trace.progress * 100);
  return (
    <section aria-labelledby="trace-heading">
      <Heading id="trace-heading">Trace</Heading>
      <Bar label="Trace" value={trace.progress} tone="danger" />
      <p className="mt-1 text-xs text-rose-300">
        {trace.exact
          ? `${percent}% · on ${trace.hop_name} · ${trace.left_seconds.toFixed(1)} s to your gateway`
          : `Somewhere past ${percent}%. A TraceMeter would tell you exactly.`}
      </p>
    </section>
  );
}

/**
 * Records are the criminal records a server keeps, or its backup of them,
 * for a player with root there: each person, what they were convicted of,
 * where the record stands, and a button that clears it, greyed once it is
 * cleared here.
 */
function Records({ records, onCommand }: { records: CriminalRecords; onCommand: Command }) {
  return (
    <section aria-labelledby="records-heading">
      <Heading id="records-heading">{records.backup ? 'Records, backup' : 'Records'}</Heading>
      <ul className="divide-y divide-neutral-900">
        {records.list.map((r) => (
          <li key={r.person} className="flex items-start justify-between gap-2 py-1.5">
            <span className="min-w-0">
              <span className={r.cleared ? 'text-neutral-500 line-through' : 'text-neutral-100'}>
                {r.person}
              </span>
              <span className="block text-xs text-neutral-400">{r.entries.join('; ')}</span>
            </span>
            <span className="flex shrink-0 items-center gap-2 text-xs">
              <span
                className={
                  r.back ? 'text-amber-300' : r.cleared ? 'text-neutral-500' : 'text-neutral-300'
                }
              >
                {r.back ? `cleared, back in ${r.back}` : r.cleared ? 'cleared' : 'on file'}
              </span>
              <PanelButton
                tone="danger"
                disabled={r.cleared}
                onClick={() => onCommand(`record clear ${r.person}`)}
              >
                Clear
              </PanelButton>
            </span>
          </li>
        ))}
      </ul>
      <p className="mt-1 text-xs text-neutral-500">
        {records.backup
          ? `This is the copy ${records.keeper} puts its records back from each night.`
          : `${records.org} puts its records back from a backup each night: clear one there too, or it is back a day of play later.`}
      </p>
    </section>
  );
}
