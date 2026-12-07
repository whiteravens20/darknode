// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { RunState } from '../api';
import { dollars, Heading } from './ui';

/** BankPanel is the run's accounts, as `bank` lists them. */
export function BankPanel({ run }: { run: RunState }) {
  const owing = run.accounts.some((a) => a.primary && a.clean < 0);
  return (
    <section aria-labelledby="bank-heading" className="space-y-2">
      <Heading id="bank-heading">Accounts</Heading>
      <table className="w-full text-left">
        <thead className="text-xs text-neutral-500">
          <tr>
            <th className="pr-2 font-normal">Bank</th>
            <th className="pr-2 text-right font-normal">Clean</th>
            <th className="text-right font-normal">Dirty</th>
          </tr>
        </thead>
        <tbody>
          {run.accounts.map((a) => (
            <tr key={a.bank}>
              <td className="pr-2">
                {a.bank}
                {a.primary && <span className="text-neutral-500"> (yours)</span>}
              </td>
              <td className={`pr-2 text-right ${a.clean < 0 ? 'text-rose-400' : ''}`}>
                {dollars(a.clean)}
              </td>
              <td className="text-right">{dollars(a.dirty)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {owing && (
        <p className="text-xs text-rose-400">You owe money. Interest runs while you play.</p>
      )}
    </section>
  );
}
