// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { RunState } from '../api';
import { AskFirst, type Command, Heading, Note } from './ui';

/**
 * GatewayPanel is what is on the player's gateway: the copies taken, each with
 * the server it came from and a way to delete it, which asks first; and the
 * evidence clients sent, which goes only with its contract.
 */
export function GatewayPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const files = run.gateway_files;
  const evidence = (run.contracts ?? []).filter((c) => c.yours && c.evidence?.held);
  if (files.length === 0 && evidence.length === 0) {
    return <Note>Nothing on your gateway but its programs.</Note>;
  }
  // A path taken from two servers is deleted by the address of the one meant.
  const twice = (path: string) => files.filter((f) => f.path === path).length > 1;
  return (
    <section aria-labelledby="gateway-heading">
      <Heading id="gateway-heading">On your gateway</Heading>
      <ul className="divide-y divide-neutral-900">
        {files.map((f) => (
          <li key={`${f.from_ip} ${f.path}`} className="py-2">
            <div className="flex items-baseline justify-between gap-2">
              <span className="break-all text-neutral-100">{f.path}</span>
              <span className="shrink-0 text-xs text-neutral-500">{f.size_mb} MB</span>
            </div>
            <p className="text-xs text-neutral-400">from {f.from}</p>
            <div className="mt-1 flex flex-wrap items-center gap-2">
              <AskFirst
                label="Delete"
                question="Delete this copy for good?"
                confirm="Delete"
                onConfirm={() =>
                  onCommand(`gateway rm ${f.path}${twice(f.path) ? ` ${f.from_ip}` : ''}`)
                }
              />
            </div>
          </li>
        ))}
        {evidence.map((c) => (
          <li key={`evidence ${c.number}`} className="py-2">
            <div className="flex items-baseline justify-between gap-2">
              <span className="break-all text-neutral-100">{c.evidence?.name}</span>
              <span className="shrink-0 text-xs text-neutral-500">{c.evidence?.size_mb} MB</span>
            </div>
            <p className="text-xs text-neutral-400">
              evidence for contract #{c.number} · {c.work}
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
