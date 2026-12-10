// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { Fragment, type ReactNode, useEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import type { Contract, FileEntry, Line, RunState } from '../api';
import { formatSize } from '../format';
import { type Ask, AskFirst, type Command, dollars, Heading, Note, PanelButton } from './ui';

/** Preview is a file opened in the panel, on the server it was read on. */
interface Preview {
  ip: string;
  path: string;
  /** lines are the file as the server last answered for it, its path first. */
  lines: Line[];
  /** said is what the last change made from here answered. */
  said: Line[];
  /** seen is when the run last changed the record, as the lines show it. */
  seen: string | null;
  /**
   * saving is set from a change sent from here until the change is seen: the
   * change it waits for is its own, and leaves the preview open.
   */
  saving: boolean;
}

/** Refusal is what a change that did not go through answered, for its form. */
type Refusal = Line[];

/**
 * FilesPanel is what `ls` shows of the server the player is on, with a button
 * for each thing the player can do to a file. Destroying one asks first: it
 * cannot be undone, and a contract may need the file.
 *
 * A file read here opens here. A record shows its fields under its text, and
 * with root each one can be changed in place, with the record as the answer.
 * A record changed from anywhere else — typed in the terminal, say — makes
 * what is open out of date, and it closes: reading it again is a click away.
 *
 * Below the files is the evidence the player holds for contracts on this
 * server, to plant in a directory picked from the server's own.
 */
export function FilesPanel({
  run,
  onCommand,
  onAsk,
  onFocusLine,
}: {
  run: RunState;
  onCommand: Command;
  onAsk: Ask;
  onFocusLine: () => void;
}) {
  const [open, setOpen] = useState<Preview | null>(null);
  // What the list is narrowed to: a part of a path, or of a student's name.
  const [query, setQuery] = useState('');
  const connection = run.connection;
  const target = run.target;
  const here =
    connection !== null && target !== null && target.ip === connection.target.ip ? target : null;

  // What the server says now, for an answer that arrives after this render.
  const latest = useRef(here);
  latest.current = here;
  const changedAt = (path: string) =>
    latest.current?.files.find((f) => f.path === path)?.edited_at ?? null;

  const shownAt =
    open !== null && here?.ip === open.ip
      ? (here.files.find((f) => f.path === open.path)?.edited_at ?? null)
      : null;
  useEffect(() => {
    setOpen((o) => {
      if (o === null || o.seen === shownAt) return o;
      return o.saving ? { ...o, seen: shownAt, saving: false } : null;
    });
  }, [shownAt]);

  if (connection === null) return <Note>Not connected.</Note>;
  if (here === null) return <Note>The connection is still coming up.</Note>;

  const read = (path: string) => {
    const ip = here.ip;
    void onAsk(`cat ${path}`).then((lines) => {
      // What the server says before the file — an address the file gives —
      // is said above it, not shown as part of it.
      const head = Math.max(
        lines.findIndex((l) => l.kind === 'head'),
        0,
      );
      setOpen({
        ip,
        path,
        lines: lines.slice(head),
        said: lines.slice(0, head),
        seen: changedAt(path),
        saving: false,
      });
    });
  };

  /**
   * change writes a value into a field of the open record, and hands back
   * what refused it, or null once the record shows the value. The value goes
   * in quotes, as typed: what it may hold is the server's to say.
   */
  const change = async (path: string, name: string, value: string): Promise<Refusal | null> => {
    const mine = (o: Preview | null) => o !== null && o.ip === here.ip && o.path === path;
    setOpen((o) => (o !== null && mine(o) ? { ...o, saving: true } : o));
    const quoted = value.replace(/[\\"]/g, (c) => `\\${c}`);
    const answer = await onAsk(`edit ${path} ${name}="${quoted}"`);
    const head = answer.findIndex((l) => l.kind === 'head');
    if (head < 0 || answer.some((l) => l.kind === 'error')) {
      setOpen((o) => (o !== null && mine(o) ? { ...o, saving: false } : o));
      return answer;
    }
    setOpen((o) =>
      o !== null && mine(o) ? { ...o, lines: answer.slice(head), said: answer.slice(0, head) } : o,
    );
    return null;
  };

  // The directories the server's files stand in, where evidence may go.
  const dirs = [
    ...new Set(here.files.map((f) => f.path.slice(0, f.path.lastIndexOf('/')) || '/')),
  ].sort();
  const evidence = (run.contracts ?? []).filter(
    (c) => c.yours && c.evidence !== undefined && c.address === here.ip,
  );
  // Without root a player is a guest, shown only what is open to them: what a
  // server publishes under /pub, and on a public service what it keeps open.
  const guest = !connection.root && !connection.public;
  const visible = guest ? here.files.filter((f) => f.readable) : here.files;
  const sought = query.trim().toLowerCase();
  const shown = visible.filter(
    (f) =>
      sought === '' ||
      f.path.toLowerCase().includes(sought) ||
      (f.student?.toLowerCase().includes(sought) ?? false),
  );

  return (
    <section aria-labelledby="files-heading">
      <Heading id="files-heading">Files on {connection.target.name}</Heading>
      {guest && visible.length > 0 && (
        <p className="mb-2 text-xs text-neutral-400">
          You are logged in as a guest: only what is published shows. Get root for the rest.
        </p>
      )}
      {visible.length > 0 && (
        <input
          type="search"
          aria-label="Search the files"
          placeholder="Search by path or name"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Escape') setQuery('');
          }}
          autoComplete="off"
          spellCheck={false}
          className="mb-2 w-full border border-neutral-700 bg-neutral-950 px-2 py-1 text-xs text-neutral-100 placeholder:text-neutral-500 focus:border-sky-500 focus:outline-none"
        />
      )}
      {guest && visible.length === 0 ? (
        <Note>Access denied: you are logged in as a guest. Get root first.</Note>
      ) : here.files.length === 0 ? (
        <Note>Nothing on this machine.</Note>
      ) : shown.length === 0 ? (
        <Note>Nothing here matches “{query.trim()}”.</Note>
      ) : (
        <ul className="divide-y divide-neutral-900">
          {shown.map((file) => (
            <FileRow
              key={file.path}
              file={file}
              root={connection.root}
              onCommand={onCommand}
              onRead={() => read(file.path)}
            >
              {open !== null && open.ip === here.ip && open.path === file.path && (
                <Contents
                  path={file.path}
                  preview={open}
                  root={connection.root}
                  onChange={(name, value) => change(file.path, name, value)}
                  onClose={() => setOpen(null)}
                  onFocusLine={onFocusLine}
                />
              )}
            </FileRow>
          ))}
        </ul>
      )}
      {evidence.length > 0 && (
        <section aria-labelledby="evidence-heading" className="mt-3">
          <Heading id="evidence-heading">Evidence for this server</Heading>
          <ul className="divide-y divide-neutral-900">
            {evidence.map((c) => (
              <EvidenceRow
                key={c.number}
                contract={c}
                dirs={dirs}
                root={connection.root}
                onCommand={onCommand}
              />
            ))}
          </ul>
        </section>
      )}
    </section>
  );
}

/**
 * EvidenceRow is a piece of evidence a client sent with a contract to frame
 * somebody. While a copy is on the gateway it is planted in a directory
 * picked from the server's own; where the person's files are is not said
 * here, as the contract names the person and not the place. Once every copy
 * is planted another can be bought, which asks first.
 */
function EvidenceRow({
  contract,
  dirs,
  root,
  onCommand,
}: {
  contract: Contract;
  dirs: string[];
  root: boolean;
  onCommand: Command;
}) {
  const [dir, setDir] = useState('');
  const evidence = contract.evidence;
  if (evidence === undefined) return null;
  return (
    <li className="py-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="break-all text-neutral-100">{evidence.name}</span>
        <span className="shrink-0 text-xs text-neutral-500">{formatSize(evidence.size_mb)}</span>
      </div>
      <p className="text-xs text-neutral-400">
        for contract #{contract.number} · {contract.work}
      </p>
      {evidence.held ? (
        root ? (
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <select
              aria-label={`Directory for ${evidence.name}`}
              value={dir}
              onChange={(event) => setDir(event.target.value)}
              className="border border-neutral-700 bg-neutral-950 px-1 py-0.5 text-xs text-neutral-200 focus:border-emerald-500 focus:outline-none"
            >
              <option value="" disabled>
                pick a directory
              </option>
              {dirs.map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </select>
            <PanelButton
              disabled={dir === ''}
              onClick={() => onCommand(`plant ${evidence.name} ${dir}`)}
            >
              Plant
            </PanelButton>
          </div>
        ) : (
          <p className="text-xs text-neutral-400">needs root here</p>
        )
      ) : (
        <div className="mt-1 flex flex-wrap items-center gap-2">
          <span className="text-xs text-neutral-400">
            Planted. A copy in the wrong place is used up.
          </span>
          <AskFirst
            label={`Order another copy for ${dollars(evidence.price)}`}
            question={`Buy another ${evidence.name} for ${dollars(evidence.price)}?`}
            confirm="Buy"
            keep="Not now"
            tone="ok"
            onConfirm={() => onCommand(`mission evidence ${contract.number}`)}
          />
        </div>
      )}
    </li>
  );
}

function FileRow({
  file,
  root,
  onCommand,
  onRead,
  children,
}: {
  file: FileEntry;
  root: boolean;
  onCommand: Command;
  onRead: () => void;
  /** children is the file opened here, if it is. */
  children: ReactNode;
}) {
  const marks = [
    file.student !== undefined && `transcript of ${file.student}`,
    file.sensitive && 'sensitive',
    file.encrypted && 'encrypted',
    file.decrypted && 'decrypted by you',
    !file.readable && 'needs root',
    file.on_gateway &&
      (file.replaced
        ? 'on your gateway, replaced since'
        : file.before_contract
          ? 'on your gateway, taken before the contract'
          : 'on your gateway'),
    file.planted && 'planted by you',
  ].filter(Boolean);
  // A copy worth taking again: a key replaced since, or one taken before the
  // contract that wants it.
  const again = file.replaced || file.before_contract;
  return (
    <li className="py-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="break-all text-neutral-100">{file.path}</span>
        <span className="shrink-0 text-xs text-neutral-500">{formatSize(file.size_mb)}</span>
      </div>
      <p className="text-xs text-neutral-400">{marks.length > 0 ? marks.join(' · ') : 'plain'}</p>
      <div className="mt-1 flex flex-wrap items-center gap-2">
        {file.readable && !file.encrypted && <PanelButton onClick={onRead}>Read</PanelButton>}
        {file.readable && file.encrypted && (
          <PanelButton onClick={() => onCommand(`decrypt ${file.path}`)}>Decrypt</PanelButton>
        )}
        {file.readable && (!file.on_gateway || again) && !file.planted && (
          <PanelButton onClick={() => onCommand(`cp ${file.path}`)}>
            {again ? 'Copy it again' : 'Copy to your gateway'}
          </PanelButton>
        )}
        {root && (
          <AskFirst
            label="Destroy"
            question="Destroy it? Its owner has it back a day of play later."
            confirm="Destroy"
            onConfirm={() => onCommand(`rm ${file.path}`)}
          />
        )}
      </div>
      {children}
    </li>
  );
}

/** field reads a field line of a record, `  name: value`. */
function field(line: Line): { name: string; value: string } {
  const [, name = '', value = ''] = /^ {2}([^:]+): (.*)$/.exec(line.text) ?? [];
  return { name, value };
}

/**
 * paragraphs is a file's text for a panel narrower than the width it was
 * written at: the lines of a paragraph are joined, to wrap at the panel's
 * edge instead of where the file breaks them. An empty line still parts two
 * paragraphs, an indented one — an item of a list — keeps a line of its own,
 * and what the server said about the file is left as it came.
 */
function paragraphs(lines: Line[]): Line[] {
  const out: Line[] = [];
  const prose = (l: Line | undefined) => l !== undefined && !l.kind && /^\S/.test(l.text);
  for (const line of lines) {
    const text = line.text.replace(/^ {2}/, '');
    const last = out[out.length - 1];
    if (last !== undefined && prose(last) && prose({ ...line, text })) {
      out[out.length - 1] = { ...last, text: `${last.text} ${text}` };
    } else {
      out.push({ ...line, text });
    }
  }
  return out;
}

/** MARKS are the marks a transcript's fields take, best first. */
const MARKS = ['A', 'B', 'C', 'D', 'F'];

/**
 * Contents is a file opened in the panel: what is in it, and for a record its
 * fields, each with a way to change it while the player holds root, and what
 * they come to under them. A transcript's fields are marks, picked from the
 * five there are.
 */
function Contents({
  path,
  preview,
  root,
  onChange,
  onClose,
  onFocusLine,
}: {
  path: string;
  preview: Preview;
  root: boolean;
  onChange: (name: string, value: string) => Promise<Refusal | null>;
  onClose: () => void;
  onFocusLine: () => void;
}) {
  // The field being changed, what has been typed into it, and why the last
  // try was refused.
  const [editing, setEditing] = useState<{
    name: string;
    value: string;
    refusal: Refusal;
  } | null>(null);
  // The first line of the answer is the file's own path; the rest is what is
  // in it, or why it cannot be read — a table in it with its heading — and
  // for a record its fields.
  const text = paragraphs(
    preview.lines.slice(1).filter((l) => l.kind !== 'field' && l.kind !== 'total'),
  );
  const fields = preview.lines.filter((l) => l.kind === 'field').map(field);
  const totals = preview.lines.filter((l) => l.kind === 'total').map(field);
  const marks = totals.length > 0;

  const save = () => {
    if (editing === null) return;
    const { name, value } = editing;
    // The form goes at once, and the keyboard to the command line, where the
    // command is printed; a refusal brings the form back with what was typed
    // and why it was refused.
    flushSync(() => setEditing(null));
    void onChange(name, value).then((refusal) => {
      if (refusal !== null) setEditing({ name, value, refusal });
    });
  };
  const cancel = () => {
    flushSync(() => setEditing(null));
    onFocusLine();
  };

  return (
    <div
      role="region"
      aria-label={`Contents of ${path}`}
      className="mt-2 border border-neutral-800 bg-neutral-900/40 p-2"
    >
      {preview.said.map((line, i) => (
        <p key={i} className="mb-1 text-xs text-emerald-400">
          {line.text}
        </p>
      ))}
      <pre className="overflow-x-auto text-xs whitespace-pre-wrap text-neutral-200">
        {text.map((line, i) => (
          <span
            key={i}
            className={
              line.kind === 'error'
                ? 'text-rose-400'
                : line.kind === 'head'
                  ? 'whitespace-pre font-semibold text-emerald-300'
                  : line.kind === 'row'
                    ? 'whitespace-pre'
                    : ''
            }
          >
            {line.text}
            {'\n'}
          </span>
        ))}
      </pre>
      {fields.length > 0 && (
        <dl
          aria-label="Fields"
          className="mt-2 grid grid-cols-[auto_1fr] items-baseline gap-x-3 gap-y-1 border-t border-neutral-800 pt-2 text-xs"
        >
          {fields.map((f) => (
            <Fragment key={f.name}>
              <dt className="text-neutral-400">
                {editing?.name === f.name ? (
                  <label htmlFor={`field-${f.name}`}>{f.name}</label>
                ) : (
                  f.name
                )}
              </dt>
              <dd className="flex min-w-0 flex-wrap items-center gap-2">
                {editing?.name === f.name ? (
                  <form
                    className="flex min-w-0 flex-1 flex-wrap items-center gap-2"
                    onSubmit={(event) => {
                      event.preventDefault();
                      save();
                    }}
                  >
                    {marks ? (
                      <select
                        id={`field-${f.name}`}
                        value={editing.value}
                        onChange={(event) => {
                          const value = event.target.value;
                          setEditing((e) => (e === null ? e : { ...e, value }));
                        }}
                        onKeyDown={(event) => {
                          if (event.key === 'Escape') {
                            event.preventDefault();
                            cancel();
                          }
                        }}
                        autoFocus
                        className="border border-neutral-700 bg-neutral-950 px-1 text-sky-300 focus:border-sky-500 focus:outline-none"
                      >
                        {MARKS.map((m) => (
                          <option key={m} value={m}>
                            {m}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <input
                        id={`field-${f.name}`}
                        value={editing.value}
                        onChange={(event) => {
                          const value = event.target.value;
                          setEditing((e) => (e === null ? e : { ...e, value }));
                        }}
                        onKeyDown={(event) => {
                          if (event.key === 'Escape') {
                            event.preventDefault();
                            cancel();
                          }
                        }}
                        maxLength={48}
                        autoFocus
                        // What the field holds is picked when the form opens,
                        // so what is typed takes its place. After a refusal
                        // what was typed is left as it was, to be mended.
                        onFocus={(event) => {
                          if (editing.refusal.length === 0) event.currentTarget.select();
                        }}
                        autoComplete="off"
                        spellCheck={false}
                        className="min-w-0 flex-1 border border-neutral-700 bg-neutral-950 px-1 text-sky-300 focus:border-sky-500 focus:outline-none"
                      />
                    )}
                    <PanelButton type="submit">Save</PanelButton>
                    <PanelButton onClick={cancel}>Cancel</PanelButton>
                    {editing.refusal.map((line, i) => (
                      <p key={i} className="w-full text-rose-400">
                        {line.text}
                      </p>
                    ))}
                  </form>
                ) : (
                  <>
                    <span className="break-all text-sky-300">{f.value}</span>
                    {root && (
                      <PanelButton
                        onClick={() => setEditing({ name: f.name, value: f.value, refusal: [] })}
                      >
                        Edit<span className="sr-only"> {f.name}</span>
                      </PanelButton>
                    )}
                  </>
                )}
              </dd>
            </Fragment>
          ))}
          {totals.map((f) => (
            <Fragment key={f.name}>
              <dt className="border-t border-neutral-800 pt-1 text-neutral-300">{f.name}</dt>
              <dd className="border-t border-neutral-800 pt-1 font-semibold text-sky-200">
                {f.value}
              </dd>
            </Fragment>
          ))}
        </dl>
      )}
      <div className="mt-2">
        <PanelButton onClick={onClose}>Close</PanelButton>
      </div>
    </div>
  );
}
