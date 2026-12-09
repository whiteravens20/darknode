// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useEffect, useState } from 'react';
import type { Tool } from '../api';
import { Bar } from './ui';

/** FRAME is how often an animation moves, in milliseconds. */
const FRAME = 90;

/**
 * WorkAnimation is how a program at work is shown: each program its own
 * animation, as far along as the server says the program has got — the
 * letters of a password falling into place, a matrix turning to plain text,
 * bricks taken out of a wall. A player who asked for less motion is shown a
 * plain bar instead. Either way it is the program's progress bar to anything
 * that reads the page.
 */
export function WorkAnimation({ tool }: { tool: Tool }) {
  const still = useReducedMotion();
  const draw = ANIMATIONS[tool.id];
  if (still || draw === undefined) {
    return <Bar label={`${tool.name} progress`} value={tool.progress} />;
  }
  const progress = Math.min(1, Math.max(0, tool.progress));
  return (
    <div
      role="progressbar"
      aria-label={`${tool.name} progress`}
      aria-valuenow={Math.round(progress * 100)}
      aria-valuemin={0}
      aria-valuemax={100}
      className="overflow-hidden font-mono text-[12px] leading-none"
    >
      <Frames>{(frame) => draw(progress, frame)}</Frames>
    </div>
  );
}

/** Frames draws an animation one frame after another. */
function Frames({ children }: { children: (frame: number) => ReactNode }) {
  const [frame, setFrame] = useState(1);
  useEffect(() => {
    const id = window.setInterval(() => setFrame((f) => f + 1), FRAME);
    return () => window.clearInterval(id);
  }, []);
  return <div aria-hidden>{children(frame)}</div>;
}

/** useReducedMotion follows the player's wish for less motion, as it changes. */
function useReducedMotion(): boolean {
  const query = '(prefers-reduced-motion: reduce)';
  const [reduced, setReduced] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const media = window.matchMedia(query);
    const change = () => setReduced(media.matches);
    media.addEventListener('change', change);
    return () => media.removeEventListener('change', change);
  }, []);
  return reduced;
}

/**
 * noise is a number from 0 to 1 for a cell of an animation at a frame: the
 * same every time it is asked, so a frame is drawn the same twice.
 */
function noise(seed: number, cell: number, frame: number): number {
  let h =
    (Math.imul(seed, 374761393) + Math.imul(cell, 668265263) + Math.imul(frame, 1274126177)) >>> 0;
  h = Math.imul(h ^ (h >>> 15), 2246822519) >>> 0;
  h = Math.imul(h ^ (h >>> 13), 3266489917) >>> 0;
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
}

/** pick is one of a string's characters, by a number from 0 to 1. */
function pick(chars: string, n: number): string {
  return chars[Math.min(chars.length - 1, Math.floor(n * chars.length))] ?? ' ';
}

/** cells is the numbers from 0 to n − 1, for drawing n of something. */
function cells(n: number): number[] {
  return Array.from({ length: n }, (_, i) => i);
}

/** ANIMATIONS draws each program at work: its progress from 0 to 1, and the frame. */
const ANIMATIONS: Record<string, (progress: number, frame: number) => ReactNode> = {
  pass_breaker: letters,
  decrypter: matrix,
  firewall_bypass: wall,
  proxy_bypass: proxy,
  monitor_mask: mask,
  log_wiper: erase,
  log_editor: rewrite,
  private_key: pins,
  decipher: bits,
};

const PASSWORD = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789#$%&*?@';

/**
 * letters is PassBreaker: every letter not found yet jumping in search of
 * itself, the one it works on marked, and each found one kept in place.
 */
function letters(progress: number, frame: number): ReactNode {
  const n = 12;
  const found = Math.floor(progress * n);
  return (
    <div className="flex gap-[3px]">
      {cells(n).map((i) => (
        <span
          key={i}
          className={`grid h-5 w-4 place-items-center rounded-sm ${
            i < found
              ? 'bg-emerald-400/15 text-emerald-300'
              : i === found
                ? 'bg-amber-300/10 text-amber-200'
                : 'bg-white/[0.04] text-neutral-500'
          }`}
        >
          {pick(PASSWORD, noise(7, i, i < found ? 0 : frame))}
        </span>
      ))}
    </div>
  );
}

/** matrix is the Decrypter: columns of cipher falling, and the plain text left behind them. */
function matrix(progress: number, frame: number): ReactNode {
  const rows = 4;
  const cols = 22;
  const plain = Math.floor(progress * rows * cols);
  return (
    <div className="space-y-[2px]">
      {cells(rows).map((row) => (
        <div key={row} className="flex">
          {cells(cols).map((col) => {
            const at = row * cols + col;
            if (at < plain) {
              return (
                <span key={col} className="w-[0.55rem] text-emerald-300">
                  {pick('etaoinshrdlu  ', noise(11, at, 0))}
                </span>
              );
            }
            // A column falls: each row shows what the row above it showed a
            // frame before.
            const glyph = noise(13, col, frame - row);
            return (
              <span
                key={col}
                className={`w-[0.55rem] ${glyph > 0.85 ? 'text-emerald-200' : 'text-emerald-500/45'}`}
              >
                {pick('0123456789abcdef', glyph)}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}

/** wall is FirewallBypass: a wall of bricks, taken out one at a time. */
function wall(progress: number, frame: number): ReactNode {
  const rows = 3;
  const perRow = 7;
  const bricks = rows * perRow;
  // The bricks come out in an order of their own, the same every time.
  const order = cells(bricks).sort((a, b) => noise(3, a, 0) - noise(3, b, 0));
  const out = new Set(order.slice(0, Math.floor(progress * bricks)));
  const next = order[out.size];
  return (
    <div className="space-y-[3px]">
      {cells(rows).map((row) => (
        <div key={row} className={`flex gap-[3px] ${row % 2 === 1 ? 'pl-3' : ''}`}>
          {cells(perRow).map((col) => {
            const brick = row * perRow + col;
            return (
              <span
                key={col}
                className={`h-3 w-6 rounded-[2px] ${
                  out.has(brick)
                    ? 'border border-dashed border-white/10'
                    : brick === next && frame % 4 < 2
                      ? 'bg-amber-200/80'
                      : 'bg-orange-500/60'
                }`}
              />
            );
          })}
        </div>
      ))}
    </div>
  );
}

/** proxy is ProxyBypass: a stream of packets, more of it getting through the proxy as it gives. */
function proxy(progress: number, frame: number): ReactNode {
  const n = 9;
  const through = Math.floor(progress * n);
  const stream = (side: 'in' | 'out') =>
    cells(n).map((i) => {
      const packet = (i - frame) % 3 === 0;
      const flowing = side === 'in' || i < through;
      return (
        <span
          key={`${side}-${i}`}
          className={`grid h-4 w-3 place-items-center ${
            !flowing ? 'text-neutral-700' : packet ? 'text-emerald-300' : 'text-emerald-500/35'
          }`}
        >
          {flowing && packet ? '▸' : '·'}
        </span>
      );
    });
  return (
    <div className="flex items-center text-[14px]">
      {stream('in')}
      <span className="mx-1.5 grid h-6 w-8 place-items-center rounded-md border border-sky-400/40 bg-sky-400/10 text-sky-300">
        {frame % 8 < 4 ? '⇄' : '⇆'}
      </span>
      {stream('out')}
    </div>
  );
}

/** mask is MonitorMask: static spreading over the monitor's eye until it sees nothing. */
function mask(progress: number, frame: number): ReactNode {
  const n = 16;
  const covered = Math.floor(progress * n);
  return (
    <div className="flex items-center gap-2">
      <div className="space-y-[2px] text-[14px]">
        {cells(2).map((row) => (
          <div key={row} className="flex">
            {cells(n).map((i) => (
              <span
                key={i}
                className={`grid h-4 w-[0.6rem] place-items-center ${
                  i < covered ? 'text-sky-300/75' : 'text-neutral-700'
                }`}
              >
                {i < covered ? pick('░▒▓', noise(5, row * n + i, frame)) : '·'}
              </span>
            ))}
          </div>
        ))}
      </div>
      <span
        className="grid size-7 place-items-center rounded-full border border-amber-300/50 text-lg text-amber-200"
        style={{ opacity: 1 - progress * 0.85 }}
      >
        ◉
      </span>
    </div>
  );
}

/** erase is the LogWiper: lines of a log erased behind a cursor. */
function erase(progress: number, frame: number): ReactNode {
  const lines = 3;
  const width = 24;
  const gone = Math.floor(progress * lines * width);
  return (
    <div className="space-y-[3px]">
      {cells(lines).map((line) => (
        <div key={line} className="flex">
          {cells(width).map((col) => {
            const at = line * width + col;
            if (at === gone) {
              return (
                <span key={col} className="w-[0.55rem] text-emerald-300">
                  {frame % 6 < 3 ? '▌' : ' '}
                </span>
              );
            }
            return (
              <span key={col} className="w-[0.55rem] text-neutral-500">
                {at < gone ? ' ' : pick('ABCDEFGHIKLMNOPRSTUVW0123456789.:/  ', noise(17, at, 0))}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}

/**
 * rewrite is the LogEditor: where one line of a log says it came from,
 * written over a digit at a time — the digit it works on searching, the new
 * ones in place — and the lines around it left as they were.
 */
function rewrite(progress: number, frame: number): ReactNode {
  const width = 24;
  // The address the line gave and the one it is to give: real addresses of
  // one shape, so that each digit has its place in both.
  const before = address(31);
  const after = address(23);
  const start = width - before.length;
  const label = 'from ';
  const digits = cells(before.length).filter((i) => before[i] !== '.');
  const done = Math.floor(progress * digits.length);
  const at = digits[done];
  return (
    <div className="space-y-[3px]">
      {cells(3).map((line) => (
        <div key={line} className={`flex ${line === 1 ? 'bg-white/[0.04]' : ''}`}>
          {cells(width).map((col) => {
            const i = col - start;
            if (line !== 1 || i < -label.length) {
              return (
                <span key={col} className="w-[0.55rem] text-neutral-600">
                  {pick('ABCDEFGHIKLMNOPRSTUVW0123456789.:/  ', noise(19, line * width + col, 0))}
                </span>
              );
            }
            if (i < 0) {
              return (
                <span key={col} className="w-[0.55rem] text-neutral-500">
                  {label[label.length + i]}
                </span>
              );
            }
            if (before[i] === '.') {
              return (
                <span key={col} className="w-[0.55rem] text-neutral-400">
                  .
                </span>
              );
            }
            if (i === at) {
              return (
                <span key={col} className="w-[0.55rem] bg-amber-300/15 text-amber-200">
                  {pick('0123456789', noise(29, i, frame))}
                </span>
              );
            }
            const written = digits.indexOf(i) < done;
            return (
              <span
                key={col}
                className={`w-[0.55rem] ${written ? 'text-emerald-300' : 'text-neutral-400'}`}
              >
                {written ? after[i] : before[i]}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}

/** address is an IPv4 address of three, two, three and one digits, the same for a seed. */
function address(seed: number): string {
  const lowest = [100, 10, 100, 1];
  const highest = [255, 99, 255, 9];
  return lowest
    .map((low, i) => low + Math.floor(noise(seed, i, 0) * (highest[i]! - low + 1)))
    .join('.');
}

/**
 * pins is a private key loading: the pins of a lock lifted to the shear line
 * one at a time, the one it is on jumping, the rest where they fell.
 */
function pins(progress: number, frame: number): ReactNode {
  const n = 12;
  const set = Math.floor(progress * n);
  return (
    <div className="relative flex h-6 items-end gap-[3px]">
      <span aria-hidden className="absolute inset-x-0 top-1/2 h-px bg-emerald-400/40" />
      {cells(n).map((i) => {
        const height = i < set ? 50 : 15 + Math.floor(noise(41, i, i === set ? frame : 0) * 70);
        return (
          <span
            key={i}
            className={`w-2 rounded-t-sm ${
              i < set ? 'bg-emerald-300/80' : i === set ? 'bg-amber-200/80' : 'bg-neutral-600'
            }`}
            style={{ height: `${height}%` }}
          />
        );
      })}
    </div>
  );
}

/**
 * bits is Decipher: the key it searches for, bit by bit — the ones it has
 * found in place, the rest still flickering through the key space.
 */
function bits(progress: number, frame: number): ReactNode {
  const rows = 2;
  const perRow = 32;
  const n = rows * perRow;
  const found = Math.floor(progress * n);
  return (
    <div className="space-y-[2px]">
      {cells(rows).map((row) => (
        <div key={row} className="flex">
          {cells(perRow).map((col) => {
            const at = row * perRow + col;
            const settled = at < found;
            return (
              <span
                key={col}
                className={`w-[0.45rem] ${settled ? 'text-emerald-300' : 'text-emerald-500/35'}`}
              >
                {noise(43, at, settled ? 0 : frame) > 0.5 ? '1' : '0'}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}
