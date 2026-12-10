// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import type { InstanceConfig } from './api';
import { Icon, type IconName } from './icons/Icon';

/** Where the project keeps its documentation, takes support, and lives. */
const DOCS_URL = 'https://wrservices.link';
const SUPPORT_URL = 'https://ko-fi.com/whiteravens20';
const WHITE_RAVENS_URL = 'https://whiteravens.net';

/**
 * Footer stands under the pages before the game: where the source of the
 * running version is, the documentation, a way to support the project, and
 * the version itself. The source and the version are the server's to say, so
 * they show once it has answered.
 */
export function Footer({ config }: { config: InstanceConfig | null }) {
  const links: { label: string; href: string; icon: IconName }[] = [
    ...(config ? [{ label: 'Source', href: config.source, icon: 'code' as const }] : []),
    { label: 'Docs', href: DOCS_URL, icon: 'book' },
    { label: 'Support us', href: SUPPORT_URL, icon: 'heart' },
  ];
  return (
    <footer className="border-t border-white/5 px-6 py-5 text-xs text-neutral-500">
      <div className="mx-auto flex max-w-6xl flex-col items-center gap-2">
        <ul className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1">
          {links.map((link, i) => (
            <li key={link.label} className="inline-flex items-center gap-3">
              <a
                href={link.href}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-6 items-center gap-1.5 transition-colors hover:text-neutral-200"
              >
                <Icon name={link.icon} className="size-3.5" />
                {link.label}
              </a>
              {i < links.length - 1 && (
                <span aria-hidden className="text-neutral-700">
                  |
                </span>
              )}
            </li>
          ))}
        </ul>
        <p className="flex items-center gap-2">
          <a
            href={WHITE_RAVENS_URL}
            target="_blank"
            rel="noreferrer"
            className="transition-colors hover:text-neutral-200"
          >
            © White Ravens
          </a>
          {config?.version && (
            <>
              <span aria-hidden className="text-neutral-700">
                ·
              </span>
              <span>{config.version}</span>
            </>
          )}
        </p>
      </div>
    </footer>
  );
}
