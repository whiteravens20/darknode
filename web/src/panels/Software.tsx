// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { RunState, ShopItem } from '../api';
import { AskFirst, type Command, dollars, Heading, Note } from './ui';

/**
 * SoftwarePanel is the software on the gateway and what the shop sells, as
 * `tools` and `shop` list them. Spending money asks first.
 */
export function SoftwarePanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const clean = run.accounts.find((a) => a.primary)?.clean ?? 0;
  const yours = run.shop.filter((item) => item.owned > 0);
  const others = run.shop.filter((item) => item.owned === 0);
  return (
    <div className="space-y-4">
      <section aria-labelledby="yours-software-heading">
        <Heading id="yours-software-heading">On your gateway</Heading>
        {yours.length === 0 ? (
          <Note>Nothing.</Note>
        ) : (
          <ul className="divide-y divide-neutral-900">
            {yours.map((item) => (
              <ProgramRow key={item.id} item={item} onCommand={onCommand} />
            ))}
          </ul>
        )}
      </section>
      <section aria-labelledby="shop-heading">
        <div className="flex items-baseline justify-between">
          <Heading id="shop-heading">For sale</Heading>
          <span className="text-xs text-neutral-500">you have {dollars(clean)} clean</span>
        </div>
        <ul className="divide-y divide-neutral-900">
          {others.map((item) => (
            <ProgramRow key={item.id} item={item} onCommand={onCommand} />
          ))}
        </ul>
        <p className="mt-2 text-xs text-neutral-500">Processors are sold in the Gateway tab.</p>
      </section>
    </div>
  );
}

/** reachText says how far a version of a program that breaks a layer reaches. */
function reachText(reach: number): string {
  return reach === 0 ? 'any security' : `up to security ${reach}`;
}

/**
 * ProgramRow is one program: the version owned and, for one that breaks a
 * layer, how far each version reaches — the reason to buy the next.
 */
function ProgramRow({ item, onCommand }: { item: ShopItem; onCommand: Command }) {
  return (
    <li className="py-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-neutral-100">{item.name}</span>
        <span className="shrink-0 text-xs text-neutral-500">
          {item.owned > 0
            ? `v${item.owned}${item.capped ? ` · ${reachText(item.owned_reach)}` : ''}`
            : 'not yours'}
        </span>
      </div>
      <p className="text-xs text-neutral-400">{item.description}</p>
      {item.capped && item.for_sale.length > 0 && (
        <p className="text-xs text-neutral-500">
          {item.for_sale.map((v) => `v${v.version} ${reachText(v.reach)}`).join(' · ')}
        </p>
      )}
      {item.for_sale.length > 0 && (
        <div className="mt-1 flex flex-wrap items-center gap-2">
          {item.for_sale.map((v) => (
            <AskFirst
              key={v.version}
              label={`Buy v${v.version} for ${dollars(v.price)}`}
              question={`Spend ${dollars(v.price)} on ${item.name} v${v.version}?`}
              confirm="Buy"
              keep="Not now"
              tone="ok"
              onConfirm={() => onCommand(`shop buy ${item.id} ${v.version}`)}
            />
          ))}
        </div>
      )}
    </li>
  );
}
