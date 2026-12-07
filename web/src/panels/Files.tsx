// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { useState } from 'react';
import type { FileEntry, RunState } from '../api';
import { type Command, Heading, Note, PanelButton } from './ui';

/**
 * FilesPanel is what `ls` shows of the server the player is on, with a button
 * for each thing the player can do to a file. Destroying one asks first: it
 * cannot be undone, and a contract may need the file.
 */
export function FilesPanel({ run, onCommand }: { run: RunState; onCommand: Command }) {
  const connection = run.connection;
  if (connection === null) return <Note>Not connected.</Note>;
  const target = run.target;
  if (target === null || target.ip !== connection.target.ip) {
    return <Note>The connection is still coming up.</Note>;
  }
  return (
    <section aria-labelledby="files-heading">
      <Heading id="files-heading">Files on {connection.target.name}</Heading>
      {target.files.length === 0 ? (
        <Note>Nothing on this machine.</Note>
      ) : (
        <ul className="divide-y divide-neutral-900">
          {target.files.map((file) => (
            <FileRow key={file.path} file={file} root={connection.root} onCommand={onCommand} />
          ))}
        </ul>
      )}
    </section>
  );
}

function FileRow({
  file,
  root,
  onCommand,
}: {
  file: FileEntry;
  root: boolean;
  onCommand: Command;
}) {
  const [asking, setAsking] = useState(false);
  const marks = [
    file.sensitive && 'sensitive',
    file.encrypted && 'encrypted',
    !file.readable && 'needs root',
    file.on_gateway && 'on your gateway',
  ].filter(Boolean);
  return (
    <li className="py-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="break-all text-neutral-100">{file.path}</span>
        <span className="shrink-0 text-xs text-neutral-500">{file.size_mb} MB</span>
      </div>
      <p className="text-xs text-neutral-400">{marks.length > 0 ? marks.join(' · ') : 'plain'}</p>
      <div className="mt-1 flex flex-wrap items-center gap-2">
        {file.readable && !file.encrypted && (
          <PanelButton onClick={() => onCommand(`cat ${file.path}`)}>Read</PanelButton>
        )}
        {file.readable && !file.on_gateway && (
          <PanelButton onClick={() => onCommand(`cp ${file.path}`)}>
            Copy to your gateway
          </PanelButton>
        )}
        {root &&
          (asking ? (
            <>
              <span className="text-xs text-rose-300">Destroy it for good?</span>
              <PanelButton
                tone="danger"
                onClick={() => {
                  setAsking(false);
                  onCommand(`rm ${file.path}`);
                }}
              >
                Destroy
              </PanelButton>
              <PanelButton onClick={() => setAsking(false)}>Keep it</PanelButton>
            </>
          ) : (
            <PanelButton tone="danger" onClick={() => setAsking(true)}>
              Destroy…
            </PanelButton>
          ))}
      </div>
    </li>
  );
}
