// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { EndedState } from './api';
import { formatWorldTime } from './format';

/**
 * RunOver says how the last run ended and what it came to. It stands above
 * the terminal while there is no run to play — for a player who comes back to
 * a run that ended while they were away as much as for one who saw it end —
 * and goes when a new run starts. It never takes the keyboard: a line being
 * typed as the run ended goes on into the command line, and the terminal under
 * it answers as before, `run new` included.
 */
export function RunOver({ ended, onNewRun }: { ended: EndedState; onNewRun: () => void }) {
  return (
    <section
      aria-labelledby="run-over-title"
      className="mb-3 rounded-xl border border-rose-500/30 bg-rose-500/[0.07] px-4 py-3"
    >
      <h2
        id="run-over-title"
        className="font-sans text-sm font-semibold tracking-[0.08em] text-rose-300 uppercase"
      >
        This run is over
      </h2>
      {ended.reason !== '' && <p className="mt-1 text-neutral-100">{ended.reason}</p>}
      <p className="text-neutral-500">Ended {formatWorldTime(ended.at)}, world time.</p>
      <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-6">
        <dt className="text-neutral-500">Reputation</dt>
        <dd>{ended.reputation}</dd>
        <dt className="text-neutral-500">Contracts</dt>
        <dd>
          {ended.contracts} done, ${ended.paid.toLocaleString('en')} paid
        </dd>
        <dt className="text-neutral-500">Time online</dt>
        <dd>{ended.time_online}</dd>
      </dl>
      <div className="mt-3 flex items-center gap-3">
        <button
          type="button"
          onClick={onNewRun}
          className="rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-1 font-sans text-sm font-medium text-emerald-200 transition-colors hover:border-emerald-400/50 hover:bg-emerald-500/20 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400"
        >
          New run
        </button>
        <span className="text-neutral-500">or type `run new`</span>
      </div>
    </section>
  );
}
