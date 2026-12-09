// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useState } from 'react';
import { Icon, type IconName } from '../icons/Icon';
import type { Connection, Layer, RunState, Software, Tool } from '../api';
import { type Command, PanelButton } from './ui';

/** The layers in the way, in the order the server has them opened. */
const ENTRY = ['encryption', 'proxy', 'firewall', 'password', 'key'];

/** What each layer is drawn with, shut and open. */
const LAYER_ICON: Record<string, [IconName, IconName]> = {
  encryption: ['lock-code', 'lock-code'],
  proxy: ['arrows-exchange', 'arrows-exchange'],
  firewall: ['wall', 'wall'],
  password: ['lock', 'lock-open'],
  key: ['key', 'key'],
  monitor: ['eye', 'eye-off'],
};

/**
 * BreakInDiagram is the way in, drawn as blocks from the top down: the
 * gateway, the relays of the route, and the target with its defences in it —
 * the monitor first, since masking it is the thing to do first, then the
 * layers in the order they have to be opened. A layer with a program for it
 * is the button that sets the program to work; one being worked on fills a
 * bar and pulses, an open one is lit. The links between the blocks are dashed
 * until the way past them is open — the connection up, the layer above them
 * opened — and solid and lit once it is. A trace reddens the links back from
 * the target as far as it has come: to the machine it stands on, which the
 * server tells with a TraceMeter, or as far as the quarters it rounds to
 * without one.
 */
export function BreakInDiagram({
  run,
  connection,
  onCommand,
}: {
  run: RunState;
  connection: Connection;
  onCommand: Command;
}) {
  const route = connection.route;
  // How many links up from the target the trace has walked, as the server
  // lets the player know: the one from the target to the relay nearest it
  // is the first.
  const walked = run.trace?.walked ?? 0;
  const standsOn = run.trace?.exact ? run.trace.hop : -1;
  // Links and machines counted from the target up: the target is 0, the
  // relay nearest it 1, the gateway the last.
  const up = (fromTop: number) => route.length + 1 - fromTop;
  // On a public service the layers guard only what it keeps to itself, so
  // they are worth opening only where a file needs root.
  const worthOpening =
    !connection.public || (run.target?.files.some((file) => !file.readable) ?? false);
  const monitor = connection.layers.find((l) => l.name === 'monitor');
  const entry = ENTRY.flatMap((name) => connection.layers.filter((l) => l.name === name));
  const connecting = connection.state === 'CONNECTING';
  // The route is open once the connection is up.
  const routeLink = (traced: boolean) => (traced ? 'traced' : connecting ? 'shut' : 'open');
  // A key layer takes a copy of the key on the gateway that still opens
  // the server.
  const keyReady = (layer: Layer) =>
    layer.key !== undefined &&
    run.gateway_files.some(
      (f) => f.path === layer.key?.path && f.opens === connection.target.name && f.key_left !== '',
    );
  const block = (layer: Layer) => (
    <LayerBlock
      layer={layer}
      program={programFor(run.software, layer.name)}
      tool={connection.tools.find((t) => toolLayer(t) === layer.name)}
      beyond={beyondReach(run, connection, layer.name)}
      keyReady={keyReady(layer)}
      connecting={connecting}
      onCommand={onCommand}
    />
  );
  return (
    <div role="group" aria-label="The way in" className="flex flex-col items-stretch">
      <Machine
        icon="device-desktop"
        name="Gateway"
        note="your gateway"
        traced={standsOn === up(0)}
      />
      {route.map((relay, i) => (
        <div key={`${relay.ip}-${i}`} className="flex flex-col items-stretch">
          <Link state={routeLink(walked >= up(i))} />
          <Machine icon="router" name={relay.name} note="relay" traced={standsOn === up(i + 1)} />
        </div>
      ))}
      <Link state={routeLink(walked >= 1)} />
      <section
        aria-label={connection.target.name}
        className={`rounded-xl border p-2.5 ${
          standsOn === 0
            ? 'border-rose-500/70 shadow-[0_0_12px_rgb(244_63_94/0.35)]'
            : connection.root
              ? 'border-emerald-400/50 bg-emerald-400/[0.04]'
              : 'border-white/10 bg-white/[0.02]'
        }`}
      >
        <div className="flex items-center gap-2">
          <Tile icon="server" tone={connection.root ? 'lit' : 'plain'} />
          <span className="min-w-0 flex-1 truncate text-neutral-100">{connection.target.name}</span>
          <span
            className={`shrink-0 text-xs ${connection.root ? 'text-emerald-400' : 'text-amber-300'}`}
          >
            {connecting
              ? 'connecting…'
              : connection.root
                ? 'root'
                : connection.public
                  ? 'a public service'
                  : 'connected, no root'}
          </span>
        </div>
        {(monitor || entry.length > 0) && worthOpening && (
          <ol aria-label="Layers" className="mt-2.5 flex flex-col">
            {/* The monitor watches the way in rather than stands in it, so
                it has no place on the line. */}
            {monitor && <li className="mb-2.5">{block(monitor)}</li>}
            {entry.map((layer, i) => (
              <li key={layer.name}>
                {block(layer)}
                {i < entry.length - 1 && <Link state={layer.open ? 'open' : 'shut'} />}
              </li>
            ))}
          </ol>
        )}
      </section>
    </div>
  );
}

/** beyondReach says whether the program for a layer is known not to reach the target. */
function beyondReach(run: RunState, connection: Connection, layer: string): boolean {
  const program = programFor(run.software, layer);
  // Only where a probe has told the player the server's security; elsewhere
  // the server says so if the program is set against it.
  const security = run.known.find((k) => k.ip === connection.target.ip)?.probe?.security;
  return (
    program !== undefined && program.reach > 0 && security !== undefined && security > program.reach
  );
}

/** programFor is the version of the program that opens the layer which `run` would set to work. */
function programFor(software: Software[], layer: string): Software | undefined {
  return software.find((s) => s.opens === layer && s.usable);
}

/** toolLayer is the layer a program at work opens, by its id. */
function toolLayer(tool: Tool): string {
  return (
    (
      {
        decipher: 'encryption',
        proxy_bypass: 'proxy',
        firewall_bypass: 'firewall',
        pass_breaker: 'password',
        monitor_mask: 'monitor',
        private_key: 'key',
      } as Record<string, string>
    )[tool.id] ?? ''
  );
}

/** Tile is the icon of a block, in a square of its own. */
function Tile({
  icon,
  tone,
  pulse = false,
}: {
  icon: IconName;
  tone: 'plain' | 'lit' | 'sky' | 'work' | 'traced';
  pulse?: boolean;
}) {
  const colour = {
    plain: 'border-white/10 bg-white/[0.03] text-neutral-300',
    lit: 'border-emerald-400/50 bg-emerald-400/15 text-emerald-300',
    sky: 'border-sky-400/50 bg-sky-400/15 text-sky-300',
    work: 'border-emerald-400/40 bg-emerald-400/10 text-emerald-300',
    traced: 'border-rose-500/60 bg-rose-500/15 text-rose-300',
  }[tone];
  return (
    <span
      className={`grid size-7 shrink-0 place-items-center rounded-lg border ${colour} ${
        pulse ? 'motion-safe:animate-pulse' : ''
      }`}
    >
      <Icon name={icon} />
    </span>
  );
}

/** Machine is the gateway or a relay: a block on the route. */
function Machine({
  icon,
  name,
  note,
  traced,
}: {
  icon: IconName;
  name: string;
  note: string;
  traced: boolean;
}) {
  return (
    <div
      role="img"
      aria-label={traced ? `${name}: the trace stands here` : `${name}: ${note}`}
      className={`flex items-center gap-2 rounded-xl border px-2.5 py-1.5 ${
        traced ? 'border-rose-500/70 shadow-[0_0_12px_rgb(244_63_94/0.35)]' : 'border-white/10'
      }`}
    >
      <Tile icon={icon} tone={traced ? 'traced' : 'plain'} pulse={traced} />
      <span className="min-w-0 flex-1 truncate text-neutral-200">{name}</span>
      <span className="shrink-0 text-xs text-neutral-500">{note}</span>
    </div>
  );
}

/**
 * Link is the line between two blocks: dashed while the way past it is shut,
 * solid and lit once it is open, red where the trace has come back along it.
 */
function Link({ state }: { state: 'shut' | 'open' | 'traced' }) {
  const line = {
    shut: 'w-px bg-[repeating-linear-gradient(180deg,rgb(255_255_255/0.35)_0_3px,transparent_3px_6px)]',
    open: 'w-[2px] rounded-full bg-emerald-400 shadow-[0_0_8px_rgb(52_211_153/0.7)]',
    traced: 'w-[3px] rounded-full bg-rose-500 shadow-[0_0_8px_rgb(244_63_94/0.7)]',
  }[state];
  return (
    <div aria-hidden data-link={state} className="flex h-4 justify-center">
      <span className={line} />
    </div>
  );
}

/**
 * LayerBlock is one defence: shut, with the button that sets its program to
 * work — or, for a key layer, that loads the key the gateway holds; being
 * worked on, with how far it has got; or open.
 */
function LayerBlock({
  layer,
  program,
  tool,
  beyond,
  keyReady,
  connecting,
  onCommand,
}: {
  layer: Layer;
  program: Software | undefined;
  tool: Tool | undefined;
  beyond: boolean;
  keyReady: boolean;
  connecting: boolean;
  onCommand: Command;
}) {
  const monitor = layer.name === 'monitor';
  const [shut, open] = LAYER_ICON[layer.name] ?? ['lock', 'lock-open'];
  let tone: 'plain' | 'lit' | 'sky' | 'work' = 'plain';
  let status: ReactNode;
  if (layer.open) {
    tone = monitor ? 'sky' : 'lit';
    status = (
      <span className={monitor ? 'text-sky-300' : 'text-emerald-400'}>
        {monitor ? 'masked' : 'open'}
      </span>
    );
  } else if (tool) {
    tone = 'work';
    status = (
      <span className="text-neutral-300">
        {layer.key ? 'Loading the key' : `${tool.name} at work`} · {Math.round(tool.progress * 100)}
        %
      </span>
    );
  } else if (layer.key) {
    status = keyReady ? (
      <span className="text-emerald-300">Load {layer.key.admin}&apos;s key</span>
    ) : (
      <span className="text-neutral-500">needs {layer.key.admin}&apos;s key</span>
    );
  } else if (program === undefined) {
    status = <span className="text-neutral-500">no program for it</span>;
  } else if (beyond) {
    status = (
      <span className="text-amber-300">
        {program.name} v{program.version} does not reach this server
      </span>
    );
  } else {
    status = (
      <span className="text-emerald-300">
        Run {program.name} v{program.version}
      </span>
    );
  }
  const body = (
    <>
      <Tile icon={layer.open ? open : shut} tone={tone} pulse={tone === 'work'} />
      <span className="min-w-0 flex-1 text-left">
        <span className="block text-neutral-100">{layer.name}</span>
        <span className="block truncate text-xs">{status}</span>
      </span>
    </>
  );
  // What a click on the block does: set its program to work, or load the
  // key.
  let action: { label: string; command: string } | undefined;
  if (!layer.open && !tool) {
    if (layer.key) {
      if (keyReady) {
        action = { label: `Load ${layer.key.admin}'s key`, command: `key ${layer.key.path}` };
      }
    } else if (program !== undefined && !beyond) {
      action = { label: `Run ${program.name} v${program.version}`, command: `run ${program.id}` };
    }
  }
  return (
    <div
      className={`relative overflow-hidden rounded-lg border ${
        layer.open
          ? monitor
            ? 'border-sky-400/40 bg-sky-400/[0.05]'
            : 'border-emerald-400/40 bg-emerald-400/[0.05]'
          : 'border-white/10 bg-neutral-950/60'
      }`}
    >
      {action ? (
        <button
          type="button"
          aria-label={action.label}
          onClick={() => onCommand(action.command)}
          className="flex w-full items-center gap-2.5 px-2.5 py-2 transition-colors hover:bg-emerald-400/[0.06] focus-visible:outline focus-visible:outline-1 focus-visible:outline-emerald-400"
        >
          {body}
        </button>
      ) : (
        <div className="flex items-center gap-2.5 px-2.5 py-2">{body}</div>
      )}
      {layer.cipher && !layer.open && (
        <CipherForm cipher={layer.cipher} connecting={connecting} onCommand={onCommand} />
      )}
      {tool && !layer.open && (
        <span
          aria-hidden
          className="absolute bottom-0 left-0 h-[2px] bg-linear-to-r from-emerald-600 to-emerald-300"
          style={{ width: `${Math.round(tool.progress * 100)}%` }}
        />
      )}
    </div>
  );
}

/**
 * CipherForm is an encrypted login worked out by hand: what it reads as, and
 * the plaintext typed back, with how many wrong answers the server still
 * takes before it cuts the connection.
 */
function CipherForm({
  cipher,
  connecting,
  onCommand,
}: {
  cipher: { text: string; left: number };
  /** connecting is a connection still coming up, which takes no answer yet. */
  connecting: boolean;
  onCommand: Command;
}) {
  const [answer, setAnswer] = useState('');
  const ready = !connecting && answer.trim() !== '';
  return (
    <form
      className="flex flex-wrap items-center gap-2 border-t border-white/5 px-2.5 py-2 text-xs"
      onSubmit={(event) => {
        event.preventDefault();
        if (!ready) return;
        onCommand(`cipher ${answer.trim()}`);
        setAnswer('');
      }}
    >
      {/* What the login reads as, and what a wrong answer still costs; the
          answer below gets the whole width. */}
      <span className="flex w-full items-baseline justify-between gap-2">
        <span className="font-mono tracking-wider text-amber-200">{cipher.text}</span>
        <span className={`shrink-0 ${cipher.left === 1 ? 'text-rose-300' : 'text-neutral-500'}`}>
          {cipher.left} wrong answer{cipher.left === 1 ? '' : 's'} left
        </span>
      </span>
      <label htmlFor="cipher-answer" className="sr-only">
        Plaintext
      </label>
      <input
        id="cipher-answer"
        value={answer}
        onChange={(event) => setAnswer(event.target.value)}
        placeholder="the plaintext"
        autoComplete="off"
        spellCheck={false}
        className="min-w-0 flex-1 border border-neutral-700 bg-neutral-950 px-1 text-sky-300 uppercase placeholder:normal-case placeholder:text-neutral-600 focus:border-sky-500 focus:outline-none"
      />
      <PanelButton type="submit" disabled={!ready}>
        Answer
      </PanelButton>
    </form>
  );
}
