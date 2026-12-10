// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useState } from 'react';
import type { Contract, OwnRecord, RunState } from '../api';
import { AskFirst, type Command, dollars, Heading, Note, PanelButton } from './ui';

/**
 * ContractsPanel is the board and the player's own contracts, as `missions`
 * lists them, with the number each one has for `mission accept <#>`. A board
 * nobody has looked at yet is dealt by looking at it.
 */
export function ContractsPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const contracts = run.contracts;
  if (contracts === null) {
    return (
      <section aria-labelledby="contracts-heading" className="space-y-2">
        <Heading id="contracts-heading">Contracts</Heading>
        <Note>Nobody has looked at the board yet this run.</Note>
        <PanelButton onClick={() => onCommand('missions')}>Look at the board</PanelButton>
      </section>
    );
  }
  const offered = contracts.filter((c) => !c.yours);
  const yours = contracts.filter((c) => c.yours);
  return (
    <div className="space-y-4">
      <section aria-labelledby="offers-heading">
        <div className="flex items-baseline justify-between">
          <Heading id="offers-heading">On offer</Heading>
          <span className="text-xs text-neutral-500">your reputation {run.reputation}</span>
        </div>
        {run.record && run.record.standing > 0 && <RecordNote record={run.record} />}
        {offered.length === 0 ? (
          <Note>Nothing on the board.</Note>
        ) : (
          <ul className="divide-y divide-neutral-900">
            {offered.map((c) => (
              <ContractRow key={c.number} contract={c}>
                {run.reputation >= c.reputation ? (
                  <PanelButton onClick={() => onCommand(`mission accept ${c.number}`)}>
                    Accept
                  </PanelButton>
                ) : (
                  <span className="text-xs text-neutral-500">
                    needs a reputation of {c.reputation}
                  </span>
                )}
              </ContractRow>
            ))}
          </ul>
        )}
      </section>
      {yours.length > 0 && (
        <section aria-labelledby="yours-heading">
          <Heading id="yours-heading">Yours</Heading>
          <ul className="divide-y divide-neutral-900">
            {yours.map((c) => (
              <ContractRow key={c.number} contract={c}>
                {run.connection === null && c.address && (
                  <PanelButton onClick={() => onCommand(`connect ${c.address}`)}>
                    Connect
                  </PanelButton>
                )}
                {c.kind === 'TRACE_HACK' ? (
                  <TraceHandIn contract={c} onCommand={onCommand} />
                ) : (
                  <PanelButton onClick={() => onCommand(`mission submit ${c.number}`)}>
                    Hand in
                  </PanelButton>
                )}
                <AskFirst
                  label="Abandon"
                  question="Drop it? Whoever was paying will remember."
                  confirm="Abandon"
                  onConfirm={() => onCommand(`mission abandon ${c.number}`)}
                />
              </ContractRow>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

/** AN_ADDRESS is what an address typed in looks like before it is sent. */
const AN_ADDRESS = /^\d{1,3}(\.\d{1,3}){3}$/;

/**
 * TraceHandIn hands a contract to trace somebody in with the address they
 * came from in the end. The client takes one answer, so it asks first.
 */
function TraceHandIn({ contract: c, onCommand }: { contract: Contract; onCommand: Command }) {
  const [open, setOpen] = useState(false);
  const [address, setAddress] = useState('');
  const [asking, setAsking] = useState(false);
  if (!open) {
    return <PanelButton onClick={() => setOpen(true)}>Hand in…</PanelButton>;
  }
  const typed = address.trim();
  if (asking) {
    return (
      <>
        <span className="font-sans text-xs text-neutral-300">
          Hand it in with {typed}? A wrong address loses the contract.
        </span>
        <PanelButton
          onClick={() => {
            setAsking(false);
            setOpen(false);
            onCommand(`mission submit ${c.number} ${typed}`);
          }}
        >
          Hand it in
        </PanelButton>
        <PanelButton onClick={() => setAsking(false)}>Not now</PanelButton>
      </>
    );
  }
  return (
    <form
      className="flex flex-wrap items-center gap-2 text-xs"
      onSubmit={(event) => {
        event.preventDefault();
        if (AN_ADDRESS.test(typed)) setAsking(true);
      }}
    >
      <label htmlFor={`origin-${c.number}`} className="text-neutral-400">
        They came from
      </label>
      <input
        id={`origin-${c.number}`}
        value={address}
        onChange={(event) => setAddress(event.target.value)}
        placeholder="an address"
        autoComplete="off"
        spellCheck={false}
        className="w-32 border border-neutral-700 bg-neutral-950 px-1 font-mono text-sky-300 placeholder:font-sans placeholder:text-neutral-600 focus:border-sky-500 focus:outline-none"
      />
      <PanelButton type="submit" disabled={!AN_ADDRESS.test(typed)}>
        Hand in…
      </PanelButton>
      <PanelButton onClick={() => setOpen(false)}>Not now</PanelButton>
    </form>
  );
}

function ContractRow({ contract, children }: { contract: Contract; children: ReactNode }) {
  return (
    <li className="py-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-neutral-100">
          <span className="text-neutral-500">#{contract.number}</span> {contract.work}
        </span>
        <span className="shrink-0 text-emerald-300">{dollars(contract.reward)}</span>
      </div>
      <p className="text-xs text-neutral-400">
        on {contract.target}
        {contract.address && ` (${contract.address})`}
        {contract.yours && ` · ${contract.left}`}
      </p>
      <div className="mt-1 flex flex-wrap items-center gap-2">{children}</div>
    </li>
  );
}

/**
 * RecordNote says what the agent's record costs on the board, in the words
 * `missions` uses: the offers it keeps from them, and how much less what they
 * take on pays.
 */
function RecordNote({ record }: { record: OwnRecord }) {
  const entries = record.standing === 1 ? 'one entry' : `${record.standing} entries`;
  const offers = record.kept === 1 ? 'offer is' : 'offers are';
  return (
    <p className="mb-2 text-xs text-rose-300">
      {record.org} hold {entries} on you: {record.kept} {offers} kept from you, and what you take on
      pays {record.cut}% less. Clear your record at {record.keeper} and on its archive.
    </p>
  );
}
