// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import {
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from 'react';
import type { KnownServer, RunState, ServerRef } from '../api';
import { Icon } from '../icons/Icon';
import { ServerCard } from './Servers';
import { type Command, PanelButton } from './ui';

/** The grid goes on past the world's edges, to fill a pane of any shape. */
const GRID = Array.from({ length: 41 }, (_, i) => i * 10 - 150);

/** A point on the screen, in pixels from the top left of the map. */
interface Point {
  x: number;
  y: number;
}

/** Size is the width and height of the drawing on the screen. */
interface Size {
  w: number;
  h: number;
}

/**
 * onScreen turns a place in the world (0 to 100 each way) into a point on the
 * screen. The world is drawn as a square as large as the drawing allows, in
 * its middle, as the SVG draws a viewBox it is told to fit.
 */
function onScreen({ x, y }: Point, { w, h }: Size): Point {
  const scale = Math.min(w, h) / 100;
  return { x: (w - 100 * scale) / 2 + x * scale, y: (h - 100 * scale) / 2 + y * scale };
}

/** Anchor is which end of a name stands at the point it is written at. */
type Anchor = 'start' | 'middle' | 'end';

/** Name is where a name is written on the map: its baseline, in the world's units. */
interface Name {
  x: number;
  y: number;
  anchor: Anchor;
}

/** Box is a stretch of the map, in the world's units. */
interface Box {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

/**
 * LETTER is about how wide a letter of a name on the map is, for the size it
 * is written in: a little more than most of them, so that a name is not
 * thought clear of something it touches.
 */
const LETTER = 0.55;

/**
 * boxOf is about where a name written on the map lies. The map does not
 * measure what it writes: its letters are near enough one width.
 */
function boxOf(text: string, at: Name, font: number): Box {
  const w = text.length * font * LETTER;
  const x0 = at.anchor === 'start' ? at.x : at.anchor === 'end' ? at.x - w : at.x - w / 2;
  return { x0, x1: x0 + w, y0: at.y - font * 0.8, y1: at.y + font * 0.25 };
}

/** around is the stretch of the map within reach of a point. */
function around({ x, y }: Point, reach: number): Box {
  return { x0: x - reach, x1: x + reach, y0: y - reach, y1: y + reach };
}

function meets(a: Box, b: Box): boolean {
  return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;
}

/**
 * cheaper compares two costs, the first number weighing most; where they
 * are the same, the one already chosen stays.
 */
function cheaper(a: number[], b: number[]): boolean {
  const at = a.findIndex((value, k) => value !== b[k]);
  return at >= 0 && (a[at] ?? 0) < (b[at] ?? 0);
}

/**
 * layNames finds where the names on the map go. A server is named over its
 * dot, or where that would cover the gateway, another name or a dot, under
 * it, to its right or to its left — whichever covers least, the gateway
 * counting most. The gateway's own name goes on its right, its left, under or
 * over it, whichever covers no server's name or dot, and its right where
 * every side does. The server connected to is named first. px is a pixel in
 * the world's units.
 */
function layNames(gateway: Point, servers: KnownServer[], named: KnownServer[], px: number) {
  const font = 12 * px;
  const gap = 1.5 + 5 * px;
  const square = around(gateway, 1.9);
  const written: Box[] = [];
  const names = named.map((server) => {
    const over: Name = {
      x: server.x,
      y: server.y - gap,
      anchor: server.x > 70 ? 'end' : server.x < 30 ? 'start' : 'middle',
    };
    const spots: Name[] = [
      over,
      { ...over, y: server.y + gap + font * 0.8 },
      { x: server.x + gap, y: server.y + font * 0.3, anchor: 'start' },
      { x: server.x - gap, y: server.y + font * 0.3, anchor: 'end' },
    ];
    const dots = servers.filter((s) => s.ip !== server.ip).map((s) => around(s, 1.2));
    const cost = (at: Name) => {
      const box = boxOf(server.name, at, font);
      return [
        meets(box, square) ? 1 : 0,
        written.filter((b) => meets(box, b)).length,
        dots.filter((b) => meets(box, b)).length,
      ];
    };
    const at = spots.reduce((best, spot) => (cheaper(cost(spot), cost(best)) ? spot : best));
    written.push(boxOf(server.name, at, font));
    return { server, at };
  });
  const taken = [...written, ...servers.map((s) => around(s, 1.2))];
  const right: Name = { x: gateway.x + 1.4 + 6 * px, y: gateway.y + 4 * px, anchor: 'start' };
  const sides: Name[] = [
    right,
    { x: gateway.x - 1.4 - 6 * px, y: gateway.y + 4 * px, anchor: 'end' },
    { x: gateway.x, y: gateway.y + 2.4 + 4 * px + font * 0.8, anchor: 'middle' },
    { x: gateway.x, y: gateway.y - 2.4 - 4 * px, anchor: 'middle' },
  ];
  const own =
    sides.find((at) => !taken.some((box) => meets(boxOf('Gateway', at, font), box))) ?? right;
  return { names, gateway: own };
}

/**
 * MapPane draws the servers the run knows where the world puts them, the
 * route the next connection takes, and the connection when one is up. It
 * stands above the terminal, beside the panels. A server is picked by
 * clicking it, and what can be done with it opens in a card beside its dot,
 * as in the list of servers; a click on the empty map, the card's own button
 * or Esc puts the card away. The route is written under the map.
 *
 * A click in the pane gives the keyboard back to the command line, as a click
 * in a panel does.
 */
export function MapPane({
  run,
  onCommand,
  onFocusLine,
  style,
}: {
  run: RunState;
  onCommand: Command;
  onFocusLine: () => void;
  style?: CSSProperties;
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
  const points = line.map((p) => `${p.x},${p.y}`).join(' ');
  const onRoute = new Set(run.route.map((s) => s.ip));
  // Where the trace stands, when a TraceMeter says it exactly.
  const tracedAt = run.trace?.exact ? run.trace.hop_name : null;
  const selected = picked === null ? undefined : byIP.get(picked);

  // The size of the drawing on the screen, for the card to find its place.
  const stage = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size | null>(null);
  useEffect(() => {
    const box = stage.current;
    if (!box) return;
    const watch = new ResizeObserver(([entry]) => {
      if (entry) setSize({ w: entry.contentRect.width, h: entry.contentRect.height });
    });
    watch.observe(box);
    return () => watch.disconnect();
  }, []);
  // A pixel in the world's units: what is written on the map keeps its size
  // on the screen, however large the map is drawn.
  const px = size ? 100 / Math.max(1, Math.min(size.w, size.h)) : 0.4;
  // The server pointed at and the one connected to are named on the map.
  const laid = layNames(
    gateway,
    run.known,
    run.known
      .filter((s) => s.ip === pointed || s.ip === connection?.target.ip)
      .sort(
        (a, b) => Number(b.ip === connection?.target.ip) - Number(a.ip === connection?.target.ip),
      ),
    px,
  );

  return (
    <section
      aria-label="Map"
      style={style}
      onClick={(event) => {
        if (event.detail > 0) onFocusLine();
      }}
      className="flex min-h-[8rem] flex-col overflow-hidden rounded-xl border border-white/[0.06] bg-neutral-900/40"
    >
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-white/5 px-3 text-neutral-400">
        <Icon name="map-2" />
        <h2 className="text-xs font-semibold tracking-wide text-neutral-300">Map</h2>
        <Legend />
      </div>
      <div ref={stage} className="relative min-h-0 flex-1">
        <svg
          viewBox="0 0 100 100"
          role="group"
          aria-label="World map"
          className="absolute inset-0 size-full bg-[radial-gradient(ellipse_at_center,rgb(16_185_129/0.07),transparent_70%)]"
        >
          {/* The empty map: a click on it puts the card away. */}
          <rect
            x={-150}
            y={-150}
            width={400}
            height={400}
            fill="transparent"
            onClick={() => setPicked(null)}
          />
          {GRID.map((at) => (
            <g key={at} className="stroke-white/[0.045]" strokeWidth={0.2} pointerEvents="none">
              <line x1={at} y1={-150} x2={at} y2={250} />
              <line x1={-150} y1={at} x2={250} y2={at} />
            </g>
          ))}
          {line.length > 1 && (
            <>
              <polyline
                points={points}
                fill="none"
                className="stroke-amber-300/20"
                strokeWidth={1.8}
                strokeLinejoin="round"
              />
              <polyline
                points={points}
                fill="none"
                className="stroke-amber-300"
                strokeWidth={0.5}
                strokeLinejoin="round"
                strokeDasharray={connection ? undefined : '1.5 1'}
              />
            </>
          )}
          <g role="group" aria-label="Your gateway">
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
              x={gateway.x - 2.4}
              y={gateway.y - 2.4}
              width={4.8}
              height={4.8}
              rx={1.2}
              className="fill-emerald-400/15"
            />
            <rect
              x={gateway.x - 1.4}
              y={gateway.y - 1.4}
              width={2.8}
              height={2.8}
              rx={0.5}
              className="fill-emerald-400"
            />
            <text
              x={laid.gateway.x}
              y={laid.gateway.y}
              textAnchor={laid.gateway.anchor}
              fontSize={12 * px}
              fontWeight={500}
              strokeWidth={3 * px}
              strokeLinejoin="round"
              paintOrder="stroke"
              pointerEvents="none"
              className="fill-emerald-300 stroke-neutral-950"
            >
              Gateway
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
              onPoint={(on) =>
                setPointed((now) => (on ? server.ip : now === server.ip ? null : now))
              }
              onPick={() => setPicked(server.ip === picked ? null : server.ip)}
            />
          ))}
          {/* The names go over every dot, in a layer of their own: a name never
              hides under a dot drawn after it, and a dot is only its circle.
              The card of a picked server says its name, so only the server
              pointed at and the one connected to are named on the map. */}
          {laid.names.map(({ server, at }) => (
            <text
              key={server.ip}
              x={at.x}
              y={at.y}
              fontSize={12 * px}
              fontWeight={500}
              strokeWidth={3 * px}
              strokeLinejoin="round"
              paintOrder="stroke"
              textAnchor={at.anchor}
              pointerEvents="none"
              className="fill-neutral-100 stroke-neutral-950"
            >
              {server.name}
            </text>
          ))}
        </svg>
        {selected && size && (
          <Card
            at={onScreen(selected, size)}
            size={size}
            servers={run.known.filter((s) => s.ip !== selected.ip).map((p) => onScreen(p, size))}
            clear={[onScreen(gateway, size)]}
            label={selected.name}
            onClose={() => setPicked(null)}
          >
            <ServerCard server={selected} run={run} onCommand={onCommand} />
          </Card>
        )}
      </div>
      <div className="flex min-h-9 shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-t border-white/5 px-3 py-1.5 font-mono text-xs">
        <span className="font-sans text-[11px] font-semibold tracking-[0.08em] text-neutral-500 uppercase">
          Route
        </span>
        <span className="text-neutral-300">
          {['your gateway', ...run.route.map((s) => s.name), 'the server you connect to'].join(
            ' → ',
          )}
        </span>
        {run.route.length > 0 && connection === null && (
          <PanelButton onClick={() => onCommand('bounce clear')}>Clear the route</PanelButton>
        )}
        {!selected && (
          <span className="ml-auto font-sans text-neutral-500">Pick a server on the map.</span>
        )}
      </div>
    </section>
  );
}

/** How far the card stands from the dot it belongs to, and from the edges. */
const GAP = 14;
const EDGE = 8;
/** How close to the card a dot may come before the card counts as covering it. */
const REACH = 10;

/**
 * place finds where a card of the given size goes for a dot: right beside it,
 * left, below or above, or out in the empty margin of the drawing on the same
 * side, always inside the drawing. It takes the place that covers the fewest
 * servers — so that the ones around the picked one can still be clicked —
 * then the fewest of the other points to keep clear, then the one nearest the
 * dot.
 */
function place(dot: Point, card: Size, size: Size, servers: Point[], clear: Point[]): Point {
  const side = Math.min(size.w, size.h);
  const left = (size.w - side) / 2;
  const top = (size.h - side) / 2;
  const hold = (value: number, most: number) => Math.min(Math.max(value, EDGE), most);
  const spots = [
    { x: dot.x + GAP, y: dot.y - card.h / 2 },
    { x: dot.x - GAP - card.w, y: dot.y - card.h / 2 },
    { x: dot.x - card.w / 2, y: dot.y + GAP },
    { x: dot.x - card.w / 2, y: dot.y - GAP - card.h },
    { x: left + side + GAP, y: dot.y - card.h / 2 },
    { x: left - GAP - card.w, y: dot.y - card.h / 2 },
    { x: dot.x - card.w / 2, y: top + side + GAP },
    { x: dot.x - card.w / 2, y: top - GAP - card.h },
  ].map((spot) => ({
    x: hold(spot.x, size.w - card.w - EDGE),
    y: hold(spot.y, size.h - card.h - EDGE),
  }));
  const under = (spot: Point, points: Point[]) =>
    points.filter(
      (p) =>
        p.x > spot.x - REACH &&
        p.x < spot.x + card.w + REACH &&
        p.y > spot.y - REACH &&
        p.y < spot.y + card.h + REACH,
    ).length;
  const cost = (spot: Point) => [
    under(spot, [dot, ...servers]),
    under(spot, clear),
    Math.hypot(spot.x + card.w / 2 - dot.x, spot.y + card.h / 2 - dot.y),
  ];
  return spots.reduce((best, spot) => (cheaper(cost(spot), cost(best)) ? spot : best));
}

/**
 * nearest is the point of a card closest to a dot, where the line from the dot
 * to a card set apart from it ends.
 */
function nearest(dot: Point, spot: Point, card: Size): Point {
  return {
    x: Math.min(Math.max(dot.x, spot.x), spot.x + card.w),
    y: Math.min(Math.max(dot.y, spot.y), spot.y + card.h),
  };
}

/**
 * Card holds what can be done with the picked server, beside its dot or, where
 * that would hide other servers, out in the margin with a line to the dot.
 * Where it goes depends on its own size, which it measures as it is drawn.
 */
function Card({
  at,
  size,
  servers,
  clear,
  label,
  onClose,
  children,
}: {
  at: Point;
  size: Size;
  servers: Point[];
  clear: Point[];
  label: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const card = useRef<HTMLElement>(null);
  const [box, setBox] = useState<Size>({ w: 288, h: 150 });
  useEffect(() => {
    const element = card.current;
    if (!element) return;
    const watch = new ResizeObserver(() =>
      setBox({ w: element.offsetWidth, h: element.offsetHeight }),
    );
    watch.observe(element);
    return () => watch.disconnect();
  }, []);
  const spot = place(at, box, size, servers, clear);
  const end = nearest(at, spot, box);
  const apart = Math.hypot(end.x - at.x, end.y - at.y) > GAP + 4;
  return (
    <>
      {apart && (
        <svg aria-hidden className="pointer-events-none absolute inset-0 size-full">
          <line
            x1={at.x}
            y1={at.y}
            x2={end.x}
            y2={end.y}
            className="stroke-neutral-400/50"
            strokeWidth={1}
            strokeDasharray="3 3"
          />
        </svg>
      )}
      <section
        ref={card}
        aria-label={label}
        style={{ left: spot.x, top: spot.y }}
        onKeyDown={(event) => {
          if (event.key === 'Escape') onClose();
        }}
        className="absolute w-72 rounded-xl border border-white/10 bg-neutral-900/95 py-3 pr-9 pl-3 font-mono text-sm shadow-2xl shadow-black/60 backdrop-blur"
      >
        <button
          type="button"
          aria-label="Close"
          onClick={onClose}
          className="absolute top-2 right-2 rounded-md p-1 text-neutral-500 hover:bg-white/5 hover:text-neutral-200 focus-visible:outline-2 focus-visible:outline-emerald-400"
        >
          <Icon name="x" className="size-3.5" />
        </button>
        {children}
      </section>
    </>
  );
}

/** Legend says what the colours on the map mean. */
function Legend() {
  const items = [
    ['bg-neutral-600', 'not probed'],
    ['bg-neutral-300', 'probed'],
    ['bg-emerald-400', 'root'],
    ['bg-sky-400', 'public service'],
    ['border border-amber-300', 'on your route'],
    ['bg-amber-300', 'connected'],
    ['border border-rose-400', 'down'],
  ];
  return (
    <p className="ml-auto flex min-w-0 flex-wrap justify-end gap-x-3 overflow-hidden text-[11px] text-neutral-500">
      {items.map(([dot, label]) => (
        <span key={label} className="flex items-center gap-1 whitespace-nowrap">
          <span aria-hidden className={`size-2 rounded-full ${dot}`} />
          {label}
        </span>
      ))}
    </p>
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
    server.public && 'public service',
    server.root && 'root',
    onRoute && 'on your route',
    connected && 'connected',
    traced && 'the trace is here',
    server.down && `down, back in ${server.down}, recovery in progress by sysadmin`,
  ].filter(Boolean);
  const fill = connected
    ? 'fill-amber-300'
    : server.root
      ? 'fill-emerald-400'
      : server.public
        ? 'fill-sky-400'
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
      {(connected || server.root) && (
        <circle
          cx={server.x}
          cy={server.y}
          r={connected ? 2.6 : 2.1}
          className={connected ? 'fill-amber-300/20' : 'fill-emerald-400/15'}
          pointerEvents="none"
        />
      )}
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
      {/* A server that is down is a light gone out: a ring, nothing inside. */}
      <circle
        cx={server.x}
        cy={server.y}
        r={connected ? 1.5 : 1.2}
        className={
          server.down
            ? 'fill-neutral-950 stroke-rose-400'
            : `${fill} ${onRoute ? 'stroke-amber-300' : 'stroke-transparent'}`
        }
        strokeWidth={server.down ? 0.45 : 0.6}
      />
    </g>
  );
}
