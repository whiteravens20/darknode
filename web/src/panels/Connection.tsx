// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useState } from 'react';
import type { Connection, CriminalRecords, RunState, StaffMember, Trace } from '../api';
import { formatSize } from '../format';
import { BreakInDiagram } from './BreakIn';
import { WorkAnimation } from './Work';
import { Bar, type Command, Heading, Note, PanelButton } from './ui';

/**
 * ConnectionView is a tab of the Connection panel, under the trace.
 */
export type ConnectionView = 'way-in' | 'services' | 'records' | 'staff';

/**
 * ConnectionPanel is the live connection: the server, the button that leaves
 * it and the trace on top, and under them tabs. Way in is the way in as a
 * diagram, whose layers are the buttons that set their programs to work,
 * with the programs at work and a copy coming down the line; with root,
 * Services are the services to stop, and on a server that keeps criminal
 * records or their backup, Records are the records to clear. Every button
 * sends the command a player would type. The tab picked is kept above, so
 * that it stays picked; one that is gone shows the way in.
 */
export function ConnectionPanel({
  run,
  view,
  onView,
  onCommand,
}: {
  run: RunState;
  view: ConnectionView;
  onView: (view: ConnectionView) => void;
  onCommand: Command;
}) {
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
  const here = target !== null && target.ip === connection.target.ip ? target : null;
  const records = here?.records ?? null;
  const staff = here?.staff && here.staff.length > 0 ? here.staff : null;
  const services =
    connection.services && connection.services.length > 0 ? connection.services : null;
  const views: { id: ConnectionView; label: string }[] = [{ id: 'way-in', label: 'Way in' }];
  if (services) views.push({ id: 'services', label: 'Services' });
  if (records) views.push({ id: 'records', label: 'Records' });
  if (staff) views.push({ id: 'staff', label: 'Staff' });
  const shown = views.some((v) => v.id === view) ? view : 'way-in';
  const tabbed = views.length > 1;

  return (
    <div className="space-y-4">
      <section aria-labelledby="connection-heading">
        <Heading id="connection-heading">Connection</Heading>
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="text-neutral-100">{connection.target.name}</p>
            <p className="text-xs text-neutral-500">{connection.target.ip}</p>
          </div>
          <PanelButton onClick={() => onCommand('disconnect')}>Disconnect</PanelButton>
        </div>
        {connection.public && (
          <p className="text-xs text-neutral-500">
            What it publishes is open to read, and nothing here traces you. What it keeps to itself
            is behind root.
          </p>
        )}
      </section>

      {run.trace && <TraceSection trace={run.trace} />}

      {tabbed && (
        <div
          role="tablist"
          aria-label="On the server"
          className="flex gap-4 border-b border-white/5"
        >
          {views.map((v) => (
            <button
              key={v.id}
              type="button"
              role="tab"
              id={`connection-tab-${v.id}`}
              aria-selected={shown === v.id}
              aria-controls="connection-view"
              onClick={() => onView(v.id)}
              className={`-mb-px border-b-2 px-1 pb-1.5 font-sans text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:outline-emerald-400 ${
                shown === v.id
                  ? 'border-emerald-400 text-emerald-300'
                  : 'border-transparent text-neutral-500 hover:text-neutral-200'
              }`}
            >
              {v.label}
            </button>
          ))}
        </div>
      )}

      <div
        id="connection-view"
        role={tabbed ? 'tabpanel' : undefined}
        aria-labelledby={tabbed ? `connection-tab-${shown}` : undefined}
        className="space-y-4"
      >
        {shown === 'way-in' && <WayIn run={run} connection={connection} onCommand={onCommand} />}
        {shown === 'services' && services && <Services services={services} onCommand={onCommand} />}
        {shown === 'records' && records && <Records records={records} onCommand={onCommand} />}
        {shown === 'staff' && staff && (
          <Staff staff={staff} connection={connection} onCommand={onCommand} />
        )}
      </div>
    </div>
  );
}

/**
 * WayIn is the way into the server as a diagram, whose layers are the buttons
 * that set their programs to work, the programs at work, and a copy coming
 * down the line.
 */
function WayIn({
  run,
  connection,
  onCommand,
}: {
  run: RunState;
  connection: Connection;
  onCommand: Command;
}) {
  return (
    <>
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
              {formatSize(connection.transfer.size_mb)} ·{' '}
              {connection.transfer.left_seconds.toFixed(1)} s left
            </span>
          </p>
        </section>
      )}
    </>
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
    <section aria-label="Services">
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
  // Who the list is narrowed to: a part of a first or last name.
  const [query, setQuery] = useState('');
  const sought = query.trim().toLowerCase();
  // A row is known by its place in the list: the agent's own record is a row
  // to an entry, all under one name, and two entries can read the same.
  const shown = records.list
    .map((record, row) => ({ record, row }))
    .filter(({ record }) => sought === '' || record.person.toLowerCase().includes(sought));
  return (
    <section aria-label={records.backup ? 'Records, backup' : 'Records'}>
      <input
        type="search"
        aria-label="Search the records"
        placeholder="Search by name"
        value={query}
        onChange={(event) => setQuery(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Escape') setQuery('');
        }}
        autoComplete="off"
        spellCheck={false}
        className="mb-2 w-full border border-neutral-700 bg-neutral-950 px-2 py-1 text-xs text-neutral-100 placeholder:text-neutral-500 focus:border-sky-500 focus:outline-none"
      />
      {shown.length === 0 && <Note>No one on file matches “{query.trim()}”.</Note>}
      <ul className="divide-y divide-neutral-900">
        {shown.map(({ record: r, row }) => (
          <li key={row} className="flex items-start justify-between gap-2 py-1.5">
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
          ? `This is the copy ${records.keeper} puts its records back from a day after a change.`
          : `${records.org} puts its records back from a backup a day after a change: clear one there too, or it is back a day of play later.`}
      </p>
    </section>
  );
}

/** OUTER are the layers that stand in front of the password. */
const OUTER = ['encryption', 'proxy', 'firewall'];

/**
 * Staff are the people of the server the player may work on for its
 * password: each with their role, what a look into them found and the chance
 * of each approach after it, and buttons that look into them, send an e-mail
 * or make a call. A try waits for the layers in front of the password, and
 * none is for somebody who will not talk, or with root held.
 */
function Staff({
  staff,
  connection,
  onCommand,
}: {
  staff: StaffMember[];
  connection: Connection;
  onCommand: Command;
}) {
  const job = connection.tools.find((t) => t.id === 'social');
  const busy = job !== undefined;
  const blocked = connection.layers.some((l) => OUTER.includes(l.name) && !l.open);
  return (
    <section aria-label="Staff">
      {job && (
        <div className="mb-2">
          <p className="flex items-baseline justify-between gap-2 text-xs">
            <span className="text-neutral-200">{job.name}</span>
            <span className="text-neutral-400">{job.left_seconds.toFixed(1)} s left</span>
          </p>
          <Bar label={`${job.name} progress`} value={job.progress} />
        </div>
      )}
      <ul className="divide-y divide-neutral-900">
        {staff.map((s) => {
          const cannotTry = busy || blocked || connection.root || s.silent !== undefined;
          return (
            <li key={s.name} className="py-1.5">
              <div className="flex items-baseline justify-between gap-2">
                <span className="text-neutral-100">{s.name}</span>
                <span className="text-xs text-neutral-400">{s.role}</span>
              </div>
              <p className="text-xs text-neutral-400">
                {s.analyzed
                  ? `${s.personality ?? ''} · weak points: ${(s.weak ?? []).join(', ')}`
                  : 'not looked into yet'}
              </p>
              <p className="text-xs">
                {s.analyzed ? (
                  <span className="text-sky-300">
                    phishing {s.phish}% · a pretext call {s.pretext}%
                  </span>
                ) : (
                  <span className="text-neutral-500">chances unknown until a look</span>
                )}
                {s.silent && (
                  <span className="ml-2 text-amber-300">will not talk for {s.silent}</span>
                )}
              </p>
              <div className="mt-1 flex flex-wrap gap-2">
                {!s.analyzed && (
                  <PanelButton
                    disabled={busy}
                    onClick={() => onCommand(`social analyze ${s.name}`)}
                  >
                    Look into
                  </PanelButton>
                )}
                <PanelButton
                  tone="danger"
                  disabled={cannotTry}
                  onClick={() => onCommand(`social phish ${s.name}`)}
                >
                  Phish
                </PanelButton>
                <PanelButton
                  tone="danger"
                  disabled={cannotTry}
                  onClick={() => onCommand(`social pretext ${s.name}`)}
                >
                  Call
                </PanelButton>
              </div>
            </li>
          );
        })}
      </ul>
      <p className="mt-1 text-xs text-neutral-500">
        {connection.root
          ? 'You hold root here: nobody needs talking into anything.'
          : blocked
            ? 'Open the layers in front of the password first; a look needs nothing.'
            : 'A look makes every chance better. Every try makes the next less likely; somebody cautious writes it down, somebody paranoid reports you.'}
      </p>
    </section>
  );
}
