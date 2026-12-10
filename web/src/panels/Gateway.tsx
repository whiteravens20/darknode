// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { OwnRecord, RunState } from '../api';
import { formatSize, formatSpeed } from '../format';
import { Icon, type IconName } from '../icons/Icon';
import { AskFirst, Bar, type Command, dollars, Heading, Note, youHave } from './ui';

/**
 * GatewayPanel is the player's gateway: first the hardware it has, then what
 * is on its disk and how full it is, then the bigger parts the shop sells,
 * and once the police have booked the agent, their record.
 */
export function GatewayPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  return (
    <div className="space-y-4">
      <Hardware gateway={run.gateway} />
      <Contents run={run} onCommand={onCommand} />
      <Upgrades run={run} onCommand={onCommand} />
      {run.record && <Record record={run.record} />}
    </div>
  );
}

/**
 * Record is the agent's own record, once the police have booked them: where
 * it is kept, each entry and where it stands on the records terminal, and
 * how near it is to prison.
 */
function Record({ record }: { record: OwnRecord }) {
  return (
    <section aria-labelledby="record-heading">
      <Heading id="record-heading">Your record</Heading>
      <p className="mb-1 text-xs text-neutral-400">
        kept at {record.keeper} ({record.address})
      </p>
      <ul className="divide-y divide-neutral-900">
        {record.entries.map((e, i) => (
          <li key={i} className="flex items-baseline justify-between gap-2 py-1.5">
            <span
              className={
                e.cleared && !e.back ? 'text-neutral-500 line-through' : 'text-neutral-100'
              }
            >
              {e.text}
            </span>
            <span
              className={`shrink-0 text-xs ${
                e.back ? 'text-amber-300' : e.cleared ? 'text-neutral-500' : 'text-rose-300'
              }`}
            >
              {e.back ? `cleared, back in ${e.back}` : e.cleared ? 'cleared' : 'on file'}
            </span>
          </li>
        ))}
      </ul>
      <p className="mt-1 text-xs text-neutral-500">
        {record.standing > 0
          ? `${record.standing} of ${record.prison} stand: at ${record.prison} they lock you up. An entry stands until it is cleared on the terminal and on its archive: cleared on the terminal alone, it is back a day of play later.`
          : 'Nothing on it stands against you.'}
      </p>
    </section>
  );
}

/**
 * Upgrades are the bigger parts the shop sells: faster processors, which set
 * the pace of every program, and more memory, which lets more run at once.
 * They are bought here, beside the hardware they replace; spending money asks
 * first.
 */
function Upgrades({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const kinds = [
    {
      id: 'processors',
      heading: 'Faster processors',
      word: 'cpu',
      offers: run.upgrades.cpu,
      size: (mhz: number) => `${(mhz / 1000).toFixed(1)} GHz`,
      thing: (mhz: number) => `a ${(mhz / 1000).toFixed(1)} GHz processor`,
    },
    {
      id: 'memory',
      heading: 'More memory',
      word: 'ram',
      offers: run.upgrades.ram,
      size: (mb: number) => `${Math.floor(mb / 1024)} GB`,
      thing: (mb: number) => `${Math.floor(mb / 1024)} GB of memory`,
    },
  ].filter((k) => k.offers.length > 0);
  if (kinds.length === 0) return null;
  return (
    <>
      {kinds.map((k, i) => (
        <section key={k.id} aria-labelledby={`${k.id}-heading`}>
          <div className="flex items-baseline justify-between">
            <Heading id={`${k.id}-heading`}>{k.heading}</Heading>
            {i === 0 && <span className="text-xs text-neutral-500">{youHave(run)}</span>}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {k.offers.map((p) => (
              <AskFirst
                key={p.size}
                label={`Buy ${k.size(p.size)} for ${dollars(p.price)}`}
                question={`Spend ${dollars(p.price)} on ${k.thing(p.size)}?`}
                confirm="Buy"
                keep="Not now"
                tone="ok"
                onConfirm={() => onCommand(`shop buy ${k.word} ${p.size}`)}
              />
            ))}
          </div>
        </section>
      ))}
    </>
  );
}

/**
 * Hardware is what the gateway is built of, in the numbers and units `status`
 * prints, so that the panel and the terminal never disagree.
 */
function Hardware({ gateway: g }: { gateway: RunState['gateway'] }) {
  const parts: [IconName, string, string][] = [
    ['cpu', 'CPU', `${(g.cpu_mhz / 1000).toFixed(1)} GHz`],
    ['device-sd-card', 'RAM', `${Math.floor(g.ram_mb / 1024)} GB`],
    ['router', 'Modem', formatSpeed(g.modem_mbps)],
    ['database', 'Storage', formatSize(g.storage_mb)],
    ['network', 'Network cards', `${g.nic_count}`],
    ['shield-lock', 'Security', `${g.security}`],
  ];
  return (
    <section aria-labelledby="hardware-heading">
      <Heading id="hardware-heading">Hardware</Heading>
      <dl className="grid grid-cols-2 gap-2">
        {parts.map(([icon, part, value]) => (
          <div
            key={part}
            className="flex items-center gap-2.5 rounded-lg border border-white/5 bg-white/[0.02] px-2.5 py-2"
          >
            <Icon name={icon} className="size-4 text-neutral-500" />
            <div>
              <dt className="font-sans text-[11px] text-neutral-500">{part}</dt>
              <dd className="text-neutral-100">{value}</dd>
            </div>
          </div>
        ))}
      </dl>
    </section>
  );
}

/**
 * Contents is what is on the gateway's disk, and how full it is: the copies
 * taken, each with the server it came from and a way to delete it, which asks
 * first; and the evidence clients sent, which goes only with its contract.
 */
function Contents({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const g = run.gateway;
  const files = run.gateway_files;
  const evidence = (run.contracts ?? []).filter((c) => c.yours && c.evidence?.held);
  // A path taken from two servers is deleted by the address of the one meant.
  const twice = (path: string) => files.filter((f) => f.path === path).length > 1;
  return (
    <section aria-labelledby="disk-heading">
      <div className="flex items-baseline justify-between">
        <Heading id="disk-heading">On disk</Heading>
        <span className="text-xs text-neutral-500">
          {formatSize(g.used_mb)} of {formatSize(g.storage_mb)} used
        </span>
      </div>
      <Bar
        label="Disk used"
        value={g.used_mb / g.storage_mb}
        tone={g.used_mb > 0.9 * g.storage_mb ? 'danger' : 'ok'}
      />
      {files.length === 0 && evidence.length === 0 && (
        <Note>Nothing on your gateway but its software.</Note>
      )}
      {(files.length > 0 || evidence.length > 0) && (
        <ul className="divide-y divide-neutral-900">
          {files.map((f) => (
            <li key={`${f.from_ip} ${f.path}`} className="py-2">
              <div className="flex items-baseline justify-between gap-2">
                <span className="break-all text-neutral-100">{f.path}</span>
                <span className="shrink-0 text-xs text-neutral-500">{formatSize(f.size_mb)}</span>
              </div>
              <p className="text-xs text-neutral-400">
                from {f.from}
                {f.opens !== '' &&
                  (f.key_left !== '' ? (
                    <span className="text-emerald-400">
                      {' '}
                      · the key to {f.opens}, {f.key_left} of play left
                    </span>
                  ) : (
                    <span className="text-amber-300"> · the key to {f.opens}, replaced since</span>
                  ))}
              </p>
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
                <span className="shrink-0 text-xs text-neutral-500">
                  {formatSize(c.evidence?.size_mb ?? 0)}
                </span>
              </div>
              <p className="text-xs text-neutral-400">
                evidence for contract #{c.number} · {c.work}
              </p>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
