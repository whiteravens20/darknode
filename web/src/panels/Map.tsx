// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type KeyboardEvent, useState } from 'react';
import type { KnownServer, RunState, ServerRef } from '../api';
import { ServerCard } from './Servers';
import { type Command, Note, PanelButton } from './ui';

/**
 * MapPanel draws the servers the run knows where the world puts them, the
 * route the next connection takes, and the connection when one is up. A
 * server is picked by clicking it, and what can be done with it is below the
 * map, as in the list of servers.
 */
export function MapPanel({
  run,
  onCommand,
  wide,
  onSpread,
}: {
  run: RunState;
  onCommand: Command;
  /** wide says the map is spread over the terminal. */
  wide: boolean;
  onSpread: (on: boolean) => void;
}) {
  const [picked, setPicked] = useState<string | null>(null);
  // The server under the pointer, or with the keyboard on it, is named.
  const [pointed, setPointed] = useState<string | null>(null);
  const byIP = new Map(run.known.map((s) => [s.ip, s]));
  const connection = run.connection;
  // Every run puts its gateway in a place of its own, clear of the servers.
  const gateway = run.gateway_at;
  // The line from the gateway: the connection's own route and its target
  // while one is up, the route planned for the next one otherwise.
  const hops: ServerRef[] = connection ? [...connection.route, connection.target] : run.route;
  const line = [
    gateway,
    ...hops.map((h) => byIP.get(h.ip)).filter((s): s is KnownServer => s !== undefined),
  ];
  const onRoute = new Set(run.route.map((s) => s.ip));
  // Where the trace stands, when a TraceMeter says it exactly.
  const tracedAt = run.trace?.exact ? run.trace.hop_name : null;
  const selected = picked === null ? undefined : byIP.get(picked);

  const map = (
    <svg
      viewBox="0 0 100 100"
      role="group"
      aria-label="World map"
      className={`border border-neutral-800 bg-neutral-950 ${wide ? 'aspect-square h-full shrink-0' : 'w-full'}`}
    >
      {Array.from({ length: 9 }, (_, i) => (i + 1) * 10).map((at) => (
        <g key={at} className="stroke-neutral-900" strokeWidth={0.2}>
          <line x1={at} y1={0} x2={at} y2={100} />
          <line x1={0} y1={at} x2={100} y2={at} />
        </g>
      ))}
      {line.length > 1 && (
        <polyline
          points={line.map((p) => `${p.x},${p.y}`).join(' ')}
          fill="none"
          className="stroke-amber-300"
          strokeWidth={0.5}
          strokeDasharray={connection ? undefined : '1.5 1'}
        />
      )}
      <g aria-label="Your gateway">
        {tracedAt === 'your gateway' && (
          <circle
            cx={gateway.x}
            cy={gateway.y}
            r={3.4}
            fill="none"
            className="stroke-rose-500"
            strokeWidth={0.5}
          />
        )}
        <rect
          x={gateway.x - 1.4}
          y={gateway.y - 1.4}
          width={2.8}
          height={2.8}
          className="fill-emerald-400"
        />
        <text
          x={gateway.x + 2.4}
          y={gateway.y + 1}
          fontSize={2.6}
          pointerEvents="none"
          className="fill-emerald-300"
        >
          you
        </text>
      </g>
      {run.known.map((server) => (
        <Node
          key={server.ip}
          server={server}
          picked={server.ip === picked}
          onRoute={onRoute.has(server.ip)}
          connected={connection?.target.ip === server.ip}
          traced={tracedAt === server.name}
          onPoint={(on) => setPointed((now) => (on ? server.ip : now === server.ip ? null : now))}
          onPick={() => setPicked(server.ip === picked ? null : server.ip)}
        />
      ))}
      {/* The names go over every dot, in a layer of their own: a name never
          hides under a dot drawn after it, and a dot is only its circle. */}
      {run.known
        .filter((s) => s.ip === picked || s.ip === pointed || s.ip === connection?.target.ip)
        .map((server) => (
          <text
            key={server.ip}
            x={server.x}
            y={server.y - 3.2}
            fontSize={2.6}
            textAnchor={server.x > 70 ? 'end' : server.x < 30 ? 'start' : 'middle'}
            pointerEvents="none"
            className="fill-neutral-200"
          >
            {server.name}
          </text>
        ))}
    </svg>
  );
  // What goes with the map: the legend, the route, and the server picked.
  const beside = (
    <>
      <p className="flex flex-wrap gap-x-3 text-xs text-neutral-500">
        <span>
          <span className="text-neutral-600">●</span> not probed
        </span>
        <span>
          <span className="text-neutral-300">●</span> probed
        </span>
        <span>
          <span className="text-emerald-400">●</span> root
        </span>
        <span>
          <span className="text-amber-300">○</span> on your route
        </span>
        <span>
          <span className="text-amber-300">●</span> connected
        </span>
      </p>

      <div>
        <p className="text-xs text-neutral-300">
          Route:{' '}
          {['your gateway', ...run.route.map((s) => s.name), 'the server you connect to'].join(
            ' → ',
          )}
        </p>
        {run.route.length > 0 && connection === null && (
          <div className="mt-1">
            <PanelButton onClick={() => onCommand('bounce clear')}>Clear the route</PanelButton>
          </div>
        )}
      </div>

      {selected ? (
        <div className="border-t border-neutral-900 pt-2">
          <ServerCard server={selected} run={run} onCommand={onCommand} />
        </div>
      ) : (
        <Note>Pick a server on the map.</Note>
      )}
    </>
  );

  if (wide) {
    return (
      <div className="flex h-full gap-6">
        {map}
        <div className="w-80 shrink-0 space-y-3 overflow-y-auto">
          <PanelButton onClick={() => onSpread(false)}>Back to the terminal (Esc)</PanelButton>
          {beside}
        </div>
      </div>
    );
  }
  return (
    <div className="space-y-3">
      <div className="flex justify-end">
        <PanelButton onClick={() => onSpread(true)}>Enlarge</PanelButton>
      </div>
      {map}
      {beside}
    </div>
  );
}

/** Node is one server on the map, picked with a click, Enter or Space. */
function Node({
  server,
  picked,
  onRoute,
  connected,
  traced,
  onPoint,
  onPick,
}: {
  server: KnownServer;
  picked: boolean;
  onRoute: boolean;
  connected: boolean;
  traced: boolean;
  onPoint: (on: boolean) => void;
  onPick: () => void;
}) {
  const states = [
    server.probe === null ? 'not probed' : 'probed',
    server.root && 'root',
    onRoute && 'on your route',
    connected && 'connected',
    traced && 'the trace is here',
  ].filter(Boolean);
  const fill = connected
    ? 'fill-amber-300'
    : server.root
      ? 'fill-emerald-400'
      : server.probe === null
        ? 'fill-neutral-600'
        : 'fill-neutral-300';
  const key = (event: KeyboardEvent<SVGGElement>) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      onPick();
    }
  };
  return (
    <g
      role="button"
      tabIndex={0}
      aria-label={`${server.name}, ${server.ip}, ${states.join(', ')}`}
      aria-pressed={picked}
      onClick={onPick}
      onKeyDown={key}
      onMouseEnter={() => onPoint(true)}
      onMouseLeave={() => onPoint(false)}
      onFocus={() => onPoint(true)}
      onBlur={() => onPoint(false)}
      className="cursor-pointer outline-none"
    >
      {/* A target a little bigger than the dot. The two servers closest
          together in the world stand 2.8 apart, so the targets never overlap. */}
      <circle cx={server.x} cy={server.y} r={1.4} fill="transparent" />
      {traced && (
        <circle
          cx={server.x}
          cy={server.y}
          r={2.8}
          fill="none"
          className="stroke-rose-500"
          strokeWidth={0.5}
        />
      )}
      {picked && (
        <circle
          cx={server.x}
          cy={server.y}
          r={2.2}
          fill="none"
          className="stroke-neutral-100"
          strokeWidth={0.35}
        />
      )}
      <circle
        cx={server.x}
        cy={server.y}
        r={connected ? 1.5 : 1.2}
        className={`${fill} ${onRoute ? 'stroke-amber-300' : 'stroke-transparent'}`}
        strokeWidth={0.6}
      />
    </g>
  );
}
