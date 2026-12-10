// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

/** formatWorldTime writes a world time the way the game writes it. */
export function formatWorldTime(iso: string): string {
  const t = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())} ${pad(t.getUTCHours())}:${pad(t.getUTCMinutes())}`;
}

/**
 * formatSize writes a size kept in MB the way the game writes it: in MB, GB or
 * TB, whichever reads shortest, with a tenth where it is not whole.
 */
export function formatSize(mb: number): string {
  if (mb >= 1_000_000) return scaled(mb, 1_000_000, 'TB');
  if (mb >= 1000) return scaled(mb, 1000, 'GB');
  return `${mb} MB`;
}

/** formatSpeed writes a speed kept in Mbps the way the game writes it. */
export function formatSpeed(mbps: number): string {
  if (mbps >= 1_000_000) return scaled(mbps, 1_000_000, 'Tbps');
  if (mbps >= 1000) return scaled(mbps, 1000, 'Gbps');
  return `${mbps} Mbps`;
}

/** scaled writes an amount in a bigger unit, with a tenth where it is not whole. */
function scaled(amount: number, size: number, unit: string): string {
  const tenths = Math.floor((amount * 10 + Math.floor(size / 2)) / size);
  return tenths % 10 === 0 ? `${tenths / 10} ${unit}` : `${(tenths / 10).toFixed(1)} ${unit}`;
}
