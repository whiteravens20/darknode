// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useState } from 'react';
import type { Contract, Faction, OwnRecord, RunState } from '../api';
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
      <div className="space-y-4">
        <FactionsSection factions={run.factions} />
        <section aria-labelledby="contracts-heading" className="space-y-2">
          <Heading id="contracts-heading">Contracts</Heading>
          <Note>Nobody has looked at the board yet this run.</Note>
          <PanelButton onClick={() => onCommand('missions')}>Look at the board</PanelButton>
        </section>
      </div>
    );
  }
  const offered = contracts.filter((c) => !c.yours);
  const yours = contracts.filter((c) => c.yours);
  const hostile = run.factions.filter((f) => f.relation === 'hostile');
  return (
    <div className="space-y-4">
      <FactionsSection factions={run.factions} />
      <section aria-labelledby="offers-heading">
        <div className="flex items-baseline justify-between">
          <Heading id="offers-heading">On offer</Heading>
          <span className="text-xs text-neutral-500">your reputation {run.reputation}</span>
        </div>
        {hostile.length > 0 && <FactionNote hostile={hostile} kept={run.faction_kept} />}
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

/** What each relation looks like: the word, and the fill of the bar. */
const RELATION_TONE: Record<Faction['relation'], { word: string; fill: string }> = {
  hostile: { word: 'text-rose-300', fill: 'bg-rose-400/80' },
  neutral: { word: 'text-neutral-400', fill: 'bg-neutral-500/80' },
  friendly: { word: 'text-emerald-300', fill: 'bg-emerald-400/80' },
  allied: { word: 'text-sky-300', fill: 'bg-sky-400/80' },
};

/** Where the bands start on a bar from -100 to +100, in per cent of its width. */
const BAND_EDGES = [40, 60, 75];

/** signed writes a standing with its sign, as `factions` does. */
function signed(n: number): string {
  return n > 0 ? `+${n}` : String(n);
}

/**
 * FactionsSection is how the four factions see the agent, as `factions` shows
 * it: for each, a bar from -100 to +100 marked where hostile, friendly and
 * allied begin, the standing and what it comes to, and under them what it
 * does to the agent now.
 */
function FactionsSection({ factions }: { factions: Faction[] }) {
  return (
    <section aria-labelledby="factions-heading">
      <Heading id="factions-heading">Factions</Heading>
      <ul
        aria-label="Factions"
        className="grid grid-cols-[auto_minmax(3rem,1fr)_auto_auto] items-center gap-x-2 gap-y-1.5 text-xs"
      >
        {factions.map((f) => (
          <li key={f.name} className="col-span-4 grid grid-cols-subgrid items-center gap-y-0.5">
            <span className="text-neutral-200">{f.name}</span>
            <StandingBar faction={f} />
            <span className="text-right text-neutral-300 tabular-nums">{signed(f.standing)}</span>
            <span className={RELATION_TONE[f.relation].word}>{f.relation}</span>
            {f.does !== '' && (
              <p className="col-span-3 col-start-2 text-[11px]/snug text-neutral-500">{f.does}</p>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

/**
 * StandingBar is a standing from -100 to +100: filled from the middle to it,
 * in the colour of what it comes to, with the edges of the bands marked.
 */
function StandingBar({ faction: f }: { faction: Faction }) {
  const at = (Math.max(-100, Math.min(100, f.standing)) + 100) / 2;
  return (
    <div
      role="meter"
      aria-label={`${f.name} standing`}
      aria-valuemin={-100}
      aria-valuemax={100}
      aria-valuenow={f.standing}
      aria-valuetext={`${signed(f.standing)}, ${f.relation}`}
      className="relative h-1.5 rounded-full bg-white/5"
    >
      {BAND_EDGES.map((edge) => (
        <span
          key={edge}
          aria-hidden
          className="absolute -top-0.5 h-2.5 w-px bg-neutral-700"
          style={{ left: `${edge}%` }}
        />
      ))}
      <span aria-hidden className="absolute -top-1 left-1/2 h-3.5 w-px bg-neutral-500" />
      <span
        aria-hidden
        className={`absolute inset-y-0 rounded-full ${RELATION_TONE[f.relation].fill}`}
        style={{ left: `${Math.min(50, at)}%`, width: `${Math.abs(at - 50)}%` }}
      />
    </div>
  );
}

/**
 * FactionNote says what the hostile factions keep from the agent, in the
 * words `missions` uses: no work from MEDIUM up, how many offers that is
 * now, and the way back.
 */
function FactionNote({ hostile, kept }: { hostile: Faction[]; kept: number }) {
  const names = hostile.map((f) => f.name);
  const joined =
    names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
  const one = hostile.length === 1;
  const count =
    kept === 1 ? ' (1 offer kept from you)' : kept > 1 ? ` (${kept} offers kept from you)` : '';
  return (
    <p className="mb-2 text-xs text-rose-300">
      {joined} {one ? 'is' : 'are'} hostile to you: {one ? 'it gives' : 'they give'} you no work
      from MEDIUM up{count}, and {one ? 'its' : 'their'} work below that is the way back.
    </p>
  );
}
