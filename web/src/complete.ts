// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { CommandInfo, RunState } from './api';

/**
 * Completing a line and hinting at it as it is typed. Both only help the
 * player write a command: what may run, and what it does, is the server's to
 * decide when the line arrives.
 */

/** The commands the terminal answers by itself, which the server does not list. */
export const CLIENT_COMMANDS: CommandInfo[] = [
  { name: 'clear', usage: 'clear', summary: 'clear the screen', needs: '' },
  { name: 'history', usage: 'history', summary: 'the commands you typed', needs: '' },
  { name: 'logout', usage: 'logout', summary: 'sign out', needs: '' },
];

/** Completion is the line after Tab, and the choices when there is more than one. */
export interface Completion {
  line: string;
  options: string[];
}

/** complete finishes the last word of a line, as far as the choices agree. */
export function complete(line: string, commands: CommandInfo[], run: RunState | null): Completion {
  const words = line.split(' ');
  const last = words[words.length - 1] ?? '';
  const choices = words.length === 1 ? commandNames(commands) : argumentChoices(words, run);
  // Sorted as a person reads them: 10.0.0.2 before 10.0.0.10.
  const matching = choices
    .filter((c) => c.toLowerCase().startsWith(last.toLowerCase()))
    .sort((a, b) => a.localeCompare(b, 'en', { numeric: true }));
  if (last === '' && words.length === 1) return { line, options: [] };
  if (matching.length === 0) return { line, options: [] };
  const head = words.slice(0, -1).join(' ');
  const join = (word: string) => (head === '' ? word : `${head} ${word}`);
  if (matching.length === 1) return { line: `${join(matching[0] ?? last)} `, options: [] };
  return { line: join(commonPrefix(matching, last)), options: matching };
}

/** Hint is how the command being typed is written, and what it still needs. */
export interface Hint {
  usage: string;
  /** needs is the missing condition, empty when nothing is missing. */
  needs: string;
}

/** hint says how the command being typed is written, and what it still needs. */
export function hint(line: string, commands: CommandInfo[], run: RunState | null): Hint {
  const word = line.trim().split(/\s+/)[0]?.toLowerCase() ?? '';
  const command = [...commands, ...CLIENT_COMMANDS].find((c) => c.name === word);
  if (!command) return { usage: '', needs: '' };
  const usage = `${command.usage} — ${command.summary}`;
  if (command.needs !== '' && run === null) return { usage, needs: 'needs a run: `run new`' };
  if (command.needs === 'connection' && !run?.connection) {
    return { usage, needs: 'needs a connection: `connect <ip>`' };
  }
  return { usage, needs: '' };
}

function commandNames(commands: CommandInfo[]): string[] {
  return [...commands, ...CLIENT_COMMANDS].map((c) => c.name).sort();
}

/** argumentChoices are the words that can follow the command typed so far. */
function argumentChoices(words: string[], run: RunState | null): string[] {
  const command = words[0]?.toLowerCase() ?? '';
  const position = words.length - 1;
  const addresses = (run?.known ?? []).map((s) => s.ip);
  const programs = (run?.software ?? []).map((s) => s.id);
  const forSale = (run?.shop ?? []).filter((s) => s.for_sale.length > 0).map((s) => s.id);
  const processors = (run?.upgrades.cpu ?? []).map((p) => String(p.size));
  const memory = (run?.upgrades.ram ?? []).map((p) => String(p.size));
  const running = (run?.connection?.tools ?? []).map((t) => t.id);
  const evidence = (run?.contracts ?? []).flatMap((c) =>
    c.evidence?.held ? [c.evidence.name] : [],
  );
  const copies = [...new Set((run?.gateway_files ?? []).map((f) => f.path))];
  switch (command) {
    case 'connect':
    case 'probe':
      return position === 1 ? [...addresses, 'all', 'stop'] : [];
    case 'lookup':
      return position === 1 ? addresses : [];
    case 'bounce':
      if (position === 1) return ['add', 'clear', 'list'];
      return position === 2 && words[1]?.toLowerCase() === 'add' ? addresses : [];
    case 'run':
      return position === 1 ? ['new', ...new Set(programs)] : [];
    case 'stop':
      return position === 1 ? running : [];
    case 'log':
      return position === 1 ? ['wipe'] : [];
    case 'mission':
      return position === 1 ? ['abandon', 'accept', 'evidence', 'submit'] : [];
    case 'plant':
      return position === 1 ? evidence : [];
    case 'gateway':
      if (position === 1) return ['rm'];
      return position === 2 && words[1]?.toLowerCase() === 'rm' ? copies : [];
    case 'shop':
      if (position === 1) return ['buy'];
      if (position === 2) return ['cpu', 'ram', ...forSale];
      if (position !== 3) return [];
      return words[2]?.toLowerCase() === 'cpu'
        ? processors
        : words[2]?.toLowerCase() === 'ram'
          ? memory
          : [];
    default:
      return [];
  }
}

/** commonPrefix is how far the choices agree, never shorter than what was typed. */
function commonPrefix(choices: string[], typed: string): string {
  let prefix = choices[0] ?? typed;
  for (const c of choices.slice(1)) {
    let i = 0;
    while (i < prefix.length && i < c.length && prefix[i]?.toLowerCase() === c[i]?.toLowerCase()) {
      i++;
    }
    prefix = prefix.slice(0, i);
  }
  return prefix.length >= typed.length ? prefix : typed;
}
