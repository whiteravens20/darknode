// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { KnownServer, RunState } from '../api';
import { Bar, type Command, Heading, PanelButton } from './ui';

/**
 * ServersPanel lists the servers the run has the address of, with what a
 * probe showed of each, and the route the next connection takes. Every button
 * sends the command a player would type; what may happen is the server's to
 * decide when the line arrives.
 */
export function ServersPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  return (
    <div className="space-y-4">
      <section aria-labelledby="route-heading">
        <Heading id="route-heading">Route</Heading>
        <p className="text-neutral-300">
          {['your gateway', ...run.route.map((s) => s.name), 'the server you connect to'].join(
            ' → ',
          )}
        </p>
        {run.route.length > 0 && (
          <div className="mt-1">
            <PanelButton onClick={() => onCommand('bounce clear')}>Clear the route</PanelButton>
          </div>
        )}
      </section>
      <section aria-labelledby="servers-heading">
        <div className="flex items-baseline justify-between">
          <Heading id="servers-heading">Servers</Heading>
          {/* The second AddressProbe goes through every address not probed. */}
          {run.software.some((s) => s.id === 'address_probe' && s.version >= 2) &&
            run.known.some((k) => k.probe === null) && (
              <PanelButton disabled={run.probe !== null} onClick={() => onCommand('probe all')}>
                Probe all
              </PanelButton>
            )}
        </div>
        {run.probe !== null && run.probe.queued > 0 && (
          <p className="text-xs text-neutral-400">
            AddressProbe has {run.probe.queued} more to look at after {run.probe.name}.
          </p>
        )}
        <ul className="divide-y divide-neutral-900">
          {run.known.map((server) => (
            <li key={server.ip} className="py-2">
              <ServerCard server={server} run={run} onCommand={onCommand} />
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

/**
 * ServerCard is one server the run knows: its name and address, what a probe
 * showed of it, and the buttons for what can be done with it from here.
 */
export function ServerCard({
  server,
  run,
  onCommand,
}: {
  server: KnownServer;
  run: RunState;
  onCommand: Command;
}) {
  const connection = run.connection;
  const onRoute = run.route.some((s) => s.ip === server.ip);
  // AddressProbe looks at one server at a time.
  const probing = run.probe;
  // A server that is down answers nothing until it is back.
  const down = server.down !== undefined;
  const looking = probing !== null && probing.ip === server.ip;
  return (
    <>
      <div className="flex flex-wrap items-baseline justify-between gap-x-2">
        <span className="text-neutral-100">{server.name}</span>
        <span className="shrink-0 text-xs text-neutral-500">{server.ip}</span>
      </div>
      <p className="text-xs text-neutral-400">
        {server.public && <span className="text-sky-300">public service · </span>}
        {knownText(server)}
        {server.root && <span className="text-emerald-400"> · root</span>}
        {onRoute && <span className="text-amber-300"> · on your route</span>}
        {server.down && (
          <span className="text-rose-300">
            {' '}
            · down, back in {server.down} · recovery in progress by sysadmin
          </span>
        )}
      </p>
      <div className="mt-1 flex flex-wrap items-center gap-2">
        {looking ? (
          <>
            <span className="text-xs text-neutral-400">AddressProbe at work</span>
            <span className="w-20">
              <Bar label={`Probing ${server.name}`} value={probing.progress} />
            </span>
            <PanelButton onClick={() => onCommand('probe stop')}>Stop</PanelButton>
          </>
        ) : (
          server.probe === null && (
            <PanelButton
              disabled={probing !== null || down}
              onClick={() => onCommand(`probe ${server.ip}`)}
            >
              Probe
            </PanelButton>
          )
        )}
        {/* A public service passes no break-in through, so it is never offered
            as a relay. */}
        {!onRoute && connection === null && !server.public && (
          <PanelButton disabled={down} onClick={() => onCommand(`bounce add ${server.ip}`)}>
            Add to the route
          </PanelButton>
        )}
        {connection === null && (
          <PanelButton disabled={down} onClick={() => onCommand(`connect ${server.ip}`)}>
            Connect
          </PanelButton>
        )}
        {connection?.target.ip === server.ip && (
          <span className="text-xs text-amber-300">connected</span>
        )}
      </div>
    </>
  );
}

/** knownText is what the player knows of a server, in the terminal's words. */
function knownText(server: KnownServer): string {
  const probe = server.probe;
  if (probe === null) return 'not probed';
  const layers = probe.public ? 'open to read, no trace' : probe.layers.join(' + ');
  return `${probe.type} · security ${probe.security} · ${layers}`;
}
