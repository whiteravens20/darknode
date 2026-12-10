// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useState } from 'react';
import type { RunState, ShopItem } from '../api';
import { Icon } from '../icons/Icon';
import { AskFirst, type Command, dollars, youHave } from './ui';

/**
 * SoftwarePanel is the shop and the software on the gateway in one list, as
 * `shop` and `tools` show them: each program a line that opens on what it
 * does and on its versions, each with what sets it apart and, newer than the
 * one owned, its price. Spending money asks first.
 */
export function SoftwarePanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  return (
    <div className="space-y-2">
      <p className="text-right text-xs text-neutral-500">{youHave(run)}</p>
      <ul aria-label="Programs" className="divide-y divide-neutral-900">
        {run.shop.map((item) => (
          <ProgramRow key={item.id} item={item} onCommand={onCommand} />
        ))}
      </ul>
      <p className="text-xs text-neutral-500">Processors are sold in the Gateway tab.</p>
    </div>
  );
}

/**
 * ProgramRow is one program: its name and the version owned, which open on
 * what it does and on its versions — the one owned and each for sale — with
 * what sets each apart, which is the reason to buy the next.
 */
function ProgramRow({ item, onCommand }: { item: ShopItem; onCommand: Command }) {
  const [open, setOpen] = useState(false);
  const ownedLine = item.owned > 0 && item.owned_about !== '';
  const body = `program-${item.id}`;
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={body}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center gap-2 rounded-sm py-1.5 text-left hover:bg-white/[0.03] focus-visible:outline-2 focus-visible:outline-emerald-400"
      >
        <Icon
          name="chevron-right"
          className={`size-3 shrink-0 text-neutral-500 transition-transform ${open ? 'rotate-90' : ''}`}
        />
        <span className="text-neutral-100">{item.name}</span>
        <span
          className={`ml-auto shrink-0 text-xs ${item.owned > 0 ? 'text-emerald-400/80' : 'text-neutral-500'}`}
        >
          {item.owned > 0 ? `v${item.owned}` : 'not yours'}
        </span>
      </button>
      {open && (
        <div id={body} className="space-y-1 pb-2 pl-5">
          <p className="text-xs text-neutral-400">{item.description}</p>
          {(ownedLine || item.for_sale.length > 0) && (
            <ul
              aria-label={`Versions of ${item.name}`}
              className="divide-y divide-white/[0.06] text-xs"
            >
              {ownedLine && (
                <li className="flex items-baseline gap-2 py-1">
                  <span className="shrink-0 text-neutral-400">v{item.owned}</span>{' '}
                  <span className="min-w-0 flex-1 text-neutral-500">{item.owned_about}</span>{' '}
                  <span className="shrink-0 text-emerald-400/80">yours</span>
                </li>
              )}
              {item.for_sale.map((v) => (
                // The text starts at 12rem and takes what room the button
                // leaves: beside "Buy…" it fits, and the question asked
                // before buying, which needs more, goes on the line below.
                <li key={v.version} className="flex flex-wrap items-baseline gap-x-2 gap-y-1 py-1">
                  <span className="shrink-0 text-neutral-200">v{v.version}</span>{' '}
                  <span className="min-w-0 flex-1 basis-48 text-neutral-400">{v.about}</span>{' '}
                  <span className="ml-auto flex flex-wrap items-center justify-end gap-2">
                    <AskFirst
                      label={
                        v.free
                          ? `Take v${v.version} free`
                          : v.clean
                            ? `Buy v${v.version} for ${dollars(v.price)}, ${dollars(v.clean)} clean`
                            : `Buy v${v.version} for ${dollars(v.price)}`
                      }
                      question={
                        v.free
                          ? `Take ${item.name} v${v.version} as the universities' one gift?`
                          : v.clean
                            ? `Spend ${dollars(v.price)} on ${item.name} v${v.version}, or ${dollars(v.clean)} paid clean?`
                            : `Spend ${dollars(v.price)} on ${item.name} v${v.version}?`
                      }
                      confirm={v.free ? 'Take it' : 'Buy'}
                      keep="Not now"
                      tone="ok"
                      onConfirm={() => onCommand(`shop buy ${item.id} ${v.version}`)}
                    />
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </li>
  );
}
