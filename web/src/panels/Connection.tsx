// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { RunState, Software, Trace } from '../api';
import { Bar, type Command, Heading, PanelButton } from './ui';

/**
 * ConnectionPanel is the live connection: the layers in front of the target
 * and the program that opens each, the programs at work, a copy coming down
 * the line, and the trace. Every button sends the command a player would type.
 */
export function ConnectionPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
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

  const working = new Set(connection.tools.map((t) => t.id));
  // On a public service the layers guard only what it keeps to itself, so
  // they are worth opening only where a file needs root.
  const worthOpening =
    !connection.public || (run.target?.files.some((file) => !file.readable) ?? false);
  return (
    <div className="space-y-4">
      <section aria-labelledby="connection-heading">
        <Heading id="connection-heading">Connection</Heading>
        <p className="text-neutral-100">{connection.target.name}</p>
        <p className="text-xs text-neutral-500">
          {connection.target.ip}
          {connection.route.length > 0 && ` via ${connection.route.map((r) => r.name).join(' → ')}`}
        </p>
        <p className={connection.root ? 'text-emerald-400' : 'text-amber-300'}>
          {connection.state === 'CONNECTING'
            ? 'connecting…'
            : connection.root
              ? 'root'
              : connection.public
                ? 'a public service'
                : 'connected, no root'}
        </p>
        {connection.public && (
          <p className="text-xs text-neutral-500">
            What it publishes is open to read, and nothing here traces you.
          </p>
        )}
      </section>

      {connection.layers.length > 0 && worthOpening && (
        <section aria-labelledby="layers-heading">
          <Heading id="layers-heading">Layers</Heading>
          {connection.public && (
            <p className="text-xs text-neutral-500">What it keeps to itself is behind root.</p>
          )}
          <ul>
            {connection.layers.map((layer) => {
              const program = programFor(run.software, layer.name);
              // Whether the version reaches the server is shown only where a
              // probe has told the player its security; elsewhere the server
              // says so if the program is set against it.
              const security = run.known.find((k) => k.ip === connection.target.ip)?.probe
                ?.security;
              const beyond =
                program !== undefined &&
                program.reach > 0 &&
                security !== undefined &&
                security > program.reach;
              return (
                <li key={layer.name} className="flex items-center justify-between gap-2 py-1">
                  <span>{layer.name}</span>
                  {layer.open ? (
                    <span className="text-emerald-400">
                      {layer.name === 'monitor' ? 'masked' : 'open'}
                    </span>
                  ) : program === undefined ? (
                    <span className="text-xs text-neutral-500">no program for it</span>
                  ) : working.has(program.id) ? (
                    <span className="text-xs text-neutral-400">{program.name} at work</span>
                  ) : beyond ? (
                    <span className="text-xs text-amber-300">
                      {program.name} v{program.version} does not reach this server
                    </span>
                  ) : (
                    <PanelButton onClick={() => onCommand(`run ${program.id}`)}>
                      Run {program.name} v{program.version}
                    </PanelButton>
                  )}
                </li>
              );
            })}
          </ul>
        </section>
      )}

      {connection.tools.length > 0 && (
        <section aria-labelledby="tools-heading">
          <Heading id="tools-heading">At work</Heading>
          <ul className="space-y-2">
            {connection.tools.map((tool) => (
              <li key={tool.id}>
                <div className="flex items-baseline justify-between gap-2">
                  <span>
                    {tool.name} v{tool.version}
                  </span>
                  <span className="text-xs text-neutral-400">
                    {Math.round(tool.progress * 100)}% · {tool.left_seconds.toFixed(1)} s left
                  </span>
                </div>
                <Bar label={`${tool.name} progress`} value={tool.progress} />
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
              {connection.transfer.size_mb} MB · {connection.transfer.left_seconds.toFixed(1)} s
              left
            </span>
          </p>
        </section>
      )}

      {run.trace && <TraceSection trace={run.trace} />}

      <PanelButton onClick={() => onCommand('disconnect')}>Disconnect</PanelButton>
    </div>
  );
}

/** programFor is the newest program on the gateway that opens the layer. */
function programFor(software: Software[], layer: string): Software | undefined {
  return software
    .filter((s) => s.opens === layer)
    .reduce<Software | undefined>(
      (best, s) => (best && best.version >= s.version ? best : s),
      undefined,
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
