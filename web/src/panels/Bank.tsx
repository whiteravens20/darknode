// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useState } from 'react';
import type { CustomerAccount, RunState } from '../api';
import { AskFirst, type Command, dollars, Heading, PanelButton } from './ui';

/**
 * BankPanel is the run's money, as `bank` says it: the accounts, the bank's
 * attention to dirty money spent, the money being laundered and a way to
 * launder more; and, while the player holds root on a bank, that bank's
 * accounts with a way to take money out of them.
 */
export function BankPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const owing = run.accounts.some((a) => a.primary && a.clean < 0);
  return (
    <div className="space-y-4">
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
        {run.money.attention !== '' && (
          <p className="text-xs text-neutral-400">{run.money.attention}</p>
        )}
        {owing && (
          <p className="text-xs text-rose-400">You owe money. Interest runs while you play.</p>
        )}
      </section>
      <Laundering run={run} onCommand={onCommand} />
      <Holdings run={run} onCommand={onCommand} />
    </div>
  );
}

/**
 * Laundering is the money on its way back clean, and a way to send more
 * after it: any amount of the dirty money, all of it to begin with. It costs
 * a share and takes time, so it asks first.
 */
function Laundering({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const dirty = run.balance.dirty;
  const [typed, setTyped] = useState('');
  const [asking, setAsking] = useState(false);
  if (dirty === 0 && run.money.laundering.length === 0) return null;
  const amount = typed === '' ? dirty : Number(typed);
  const valid = Number.isInteger(amount) && amount >= 1 && amount <= dirty;
  const back = amount - Math.ceil((amount * run.money.fee) / 100);
  return (
    <section aria-labelledby="laundering-heading" className="space-y-2">
      <Heading id="laundering-heading">Laundering</Heading>
      {run.money.laundering.length > 0 && (
        <ul className="space-y-1 text-xs">
          {run.money.laundering.map((l, i) => (
            <li key={i} className="flex items-baseline justify-between gap-2">
              <span>
                {dollars(l.amount)} <span className="text-neutral-500">→</span>{' '}
                <span className="text-emerald-300">{dollars(l.back)} clean</span>
              </span>
              <span className="shrink-0 text-neutral-500">in {l.left}</span>
            </li>
          ))}
        </ul>
      )}
      {dirty > 0 && (
        <form
          className="flex flex-wrap items-center gap-2 text-xs"
          onSubmit={(event) => {
            event.preventDefault();
            if (valid) setAsking(true);
          }}
        >
          {asking ? (
            <>
              <span className="font-sans text-neutral-300">
                Launder {dollars(amount)}? {dollars(back)} comes back clean in {run.money.time} of
                play.
              </span>
              <PanelButton
                onClick={() => {
                  setAsking(false);
                  setTyped('');
                  onCommand(`launder ${amount}`);
                }}
              >
                Launder
              </PanelButton>
              <PanelButton onClick={() => setAsking(false)}>Not now</PanelButton>
            </>
          ) : (
            <>
              <label htmlFor="launder-amount" className="text-neutral-400">
                Launder $
              </label>
              <input
                id="launder-amount"
                inputMode="numeric"
                value={typed}
                onChange={(event) => setTyped(event.target.value.replace(/[^0-9]/g, ''))}
                placeholder={String(dirty)}
                autoComplete="off"
                className="w-24 border border-neutral-700 bg-neutral-950 px-1 text-sky-300 placeholder:text-neutral-500 focus:border-sky-500 focus:outline-none"
              />
              <PanelButton type="submit" disabled={!valid}>
                Launder…
              </PanelButton>
              <span className="text-neutral-500">
                less {run.money.fee}%, back in {run.money.time} of play
              </span>
            </>
          )}
        </form>
      )}
    </section>
  );
}

/**
 * Holdings are the accounts of the bank the player holds root on, as its
 * list shows them today: each can be emptied into the player's own account,
 * dirty, and where a contract asks, what is still owed goes to the client.
 * Every transfer is in the bank's log, and the first starts the trace, so
 * each asks first.
 */
function Holdings({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const accounts = run.target?.accounts;
  const bank = run.connection?.target.name;
  if (!accounts) return null;
  const then = run.trace ? 'the bank logs it' : 'the trace starts';
  return (
    <section aria-labelledby="holdings-heading" className="space-y-2">
      <Heading id="holdings-heading">Accounts at {bank}</Heading>
      <ul className="divide-y divide-neutral-900">
        {accounts.list.map((a) => (
          <Holding key={a.number} account={a} then={then} onCommand={onCommand} />
        ))}
      </ul>
    </section>
  );
}

function Holding({
  account: a,
  then,
  onCommand,
}: {
  account: CustomerAccount;
  /** then is what a transfer does beyond moving the money: the bank logs it, or the trace starts. */
  then: string;
  onCommand: Command;
}) {
  // Taking asks first, under the row, so the list keeps its one line per
  // account.
  const [asking, setAsking] = useState(false);
  return (
    <li className="space-y-1 py-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate">
          <span className="font-mono text-neutral-100">{a.number}</span>{' '}
          <span className="text-neutral-400">{a.holder}</span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          <span className={a.holds === 0 ? 'text-neutral-500' : ''}>{dollars(a.holds)}</span>
          {/* An account emptied today keeps its button, greyed, so the amounts
              stay in one column. */}
          <PanelButton
            tone="danger"
            disabled={asking || a.holds === 0}
            onClick={() => setAsking(true)}
          >
            Take…
          </PanelButton>
        </span>
      </div>
      {asking && a.holds > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-sans text-xs text-rose-300">
            Take {dollars(a.holds)} from {a.holder}? It comes to you dirty, and {then}.
          </span>
          <PanelButton
            tone="danger"
            onClick={() => {
              setAsking(false);
              onCommand(`bank hack ${a.number} ${a.holds}`);
            }}
          >
            Take it
          </PanelButton>
          <PanelButton onClick={() => setAsking(false)}>Keep it</PanelButton>
        </div>
      )}
      {a.contracts.map((c) => {
        const owed = c.amount - c.sent;
        const send = Math.min(owed, a.holds);
        return (
          <div key={c.number} className="flex flex-wrap items-center gap-2 text-xs">
            <span className="text-neutral-400">
              Contract #{c.number}: {dollars(c.sent)} of {dollars(c.amount)} to {c.to}
            </span>
            {owed <= 0 ? (
              <span className="text-emerald-300">all sent: hand it in</span>
            ) : (
              send > 0 && (
                <AskFirst
                  label={`Send ${dollars(send)}`}
                  question={`Send ${dollars(send)} to ${c.to} for ${c.client}? ${then.charAt(0).toUpperCase()}${then.slice(1)}.`}
                  confirm="Send"
                  tone="ok"
                  onConfirm={() => onCommand(`bank hack ${a.number} ${send} ${c.to}`)}
                />
              )
            )}
          </div>
        );
      })}
    </li>
  );
}
