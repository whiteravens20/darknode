// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

/**
 * The game's sounds are made in the browser, with nothing to download: a
 * quiet tick for a key or a button, two rising notes for good news, two soft
 * falling ones for bad, and a beep that climbs as a trace comes down the route. They
 * are on unless the player turns them off, and the choice is kept in this
 * browser.
 */

const STORE = 'darknode.sound';

let context: AudioContext | null = null;
let on = localStorage.getItem(STORE) !== 'off';
const watchers = new Set<(on: boolean) => void>();

/** soundOn says whether the game is heard. */
export function soundOn(): boolean {
  return on;
}

/** setSound turns the sound on or off, and keeps the choice. */
export function setSound(value: boolean): void {
  on = value;
  localStorage.setItem(STORE, value ? 'on' : 'off');
  for (const watch of watchers) watch(value);
}

/** watchSound calls back when the sound is turned on or off, until undone. */
export function watchSound(watch: (on: boolean) => void): () => void {
  watchers.add(watch);
  return () => watchers.delete(watch);
}

function audio(): AudioContext | null {
  if (!on || typeof AudioContext === 'undefined') return null;
  context ??= new AudioContext();
  // A browser keeps the sound shut until the player has done something on
  // the page; the first key or click opens it.
  if (context.state === 'suspended') void context.resume();
  return context;
}

function tone(
  hertz: number,
  seconds: number,
  shape: OscillatorType,
  volume: number,
  { glideTo, after = 0 }: { glideTo?: number; after?: number } = {},
): void {
  const ctx = audio();
  if (!ctx) return;
  const at = ctx.currentTime + after;
  const oscillator = ctx.createOscillator();
  const gain = ctx.createGain();
  oscillator.type = shape;
  oscillator.frequency.setValueAtTime(hertz, at);
  if (glideTo) oscillator.frequency.exponentialRampToValueAtTime(glideTo, at + seconds);
  gain.gain.setValueAtTime(volume, at);
  gain.gain.exponentialRampToValueAtTime(0.0001, at + seconds);
  oscillator.connect(gain).connect(ctx.destination);
  oscillator.start(at);
  oscillator.stop(at + seconds);
}

/** sound is what the game can be heard to do. */
export const sound = {
  key: () => tone(2400, 0.012, 'square', 0.006),
  click: () => tone(1500, 0.025, 'square', 0.012),
  good: () => {
    tone(660, 0.08, 'sine', 0.05);
    tone(990, 0.12, 'sine', 0.05, { after: 0.08 });
  },
  bad: () => {
    tone(392, 0.12, 'sine', 0.05);
    tone(294, 0.2, 'sine', 0.05, { after: 0.12 });
  },
  /** trace climbs with how far the trace has come, from 0 to 1. */
  trace: (progress: number) => tone(260 + 640 * progress, 0.1, 'triangle', 0.04),
};
