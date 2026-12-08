// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import {
  type KeyboardEvent,
  type PointerEvent,
  type RefObject,
  useCallback,
  useState,
} from 'react';

/** Bounds is how far a border may move, as fractions of the box it divides. */
export interface Bounds {
  min: number;
  max: number;
}

const clamp = (value: number, { min, max }: Bounds) => Math.min(max, Math.max(min, value));

/**
 * useStoredShare is a share of a box, kept in the browser under the given key,
 * so that a border dragged somewhere is found there after a reload. What is
 * read back is held within the bounds, whatever was stored.
 */
export function useStoredShare(
  key: string,
  initial: number,
  bounds: Bounds,
): [number, (share: number) => void] {
  const [share, setShare] = useState(() => {
    const stored = Number(localStorage.getItem(key));
    return clamp(stored > 0 ? stored : initial, bounds);
  });
  const set = useCallback(
    (next: number) => {
      const held = clamp(next, bounds);
      setShare(held);
      localStorage.setItem(key, String(held));
    },
    [key, bounds],
  );
  return [share, set];
}

/** How far one press of an arrow key moves a border. */
const STEP = 0.02;

/**
 * Divider is the border between two parts of the page, dragged with the
 * pointer or moved with the arrow keys. A vertical one stands between a left
 * and a right part, a horizontal one between a top and a bottom part. Its
 * value is the share of the box the first part takes.
 *
 * Let go after a drag, it gives the keyboard back to the command line, as a
 * click in a panel does; moved from the keyboard, it keeps it.
 */
export function Divider({
  orientation,
  label,
  share,
  bounds,
  onShare,
  box,
  onDone,
}: {
  orientation: 'vertical' | 'horizontal';
  label: string;
  share: number;
  bounds: Bounds;
  onShare: (share: number) => void;
  /** box is the part of the page the share is of. */
  box: RefObject<HTMLElement | null>;
  onDone: () => void;
}) {
  const vertical = orientation === 'vertical';
  const [dragging, setDragging] = useState(false);

  const move = (event: PointerEvent<HTMLDivElement>) => {
    if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
    const rect = box.current?.getBoundingClientRect();
    if (!rect) return;
    onShare(
      vertical
        ? (event.clientX - rect.left) / rect.width
        : (event.clientY - rect.top) / rect.height,
    );
  };
  const key = (event: KeyboardEvent<HTMLDivElement>) => {
    const back = vertical ? 'ArrowLeft' : 'ArrowUp';
    const on = vertical ? 'ArrowRight' : 'ArrowDown';
    if (event.key !== back && event.key !== on) return;
    event.preventDefault();
    onShare(share + (event.key === on ? STEP : -STEP));
  };

  return (
    <div
      role="separator"
      aria-orientation={orientation}
      aria-label={label}
      aria-valuenow={Math.round(share * 100)}
      aria-valuemin={Math.round(bounds.min * 100)}
      aria-valuemax={Math.round(bounds.max * 100)}
      tabIndex={0}
      onPointerDown={(event) => {
        // Pressed down, the border holds the pointer until it is let go: it
        // follows it wherever it goes, and nothing on the page is selected on
        // the way.
        event.currentTarget.setPointerCapture(event.pointerId);
        setDragging(true);
      }}
      onPointerMove={move}
      onPointerUp={(event) => {
        if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
        event.currentTarget.releasePointerCapture(event.pointerId);
        onDone();
      }}
      onLostPointerCapture={() => setDragging(false)}
      onKeyDown={key}
      className={`group flex shrink-0 touch-none items-center justify-center outline-none ${
        vertical ? 'w-2 cursor-col-resize' : 'h-2 cursor-row-resize'
      }`}
    >
      <span
        aria-hidden
        className={`rounded-full transition-colors group-hover:bg-emerald-400/60 group-focus-visible:bg-emerald-400 ${
          dragging ? 'bg-emerald-400' : 'bg-transparent'
        } ${vertical ? 'h-10 w-0.5' : 'h-0.5 w-10'}`}
      />
    </div>
  );
}
