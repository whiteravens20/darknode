// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { Fragment, type ReactNode, useEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import type { FileEntry, Line, RunState } from '../api';
import { type Ask, AskFirst, type Command, Heading, Note, PanelButton } from './ui';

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
    void onAsk(`cat ${path}`).then((lines) =>
      setOpen({ ip, path, lines, said: [], seen: changedAt(path), saving: false }),
    );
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

  return (
    <section aria-labelledby="files-heading">
      <Heading id="files-heading">Files on {connection.target.name}</Heading>
      {here.files.length === 0 ? (
        <Note>Nothing on this machine.</Note>
      ) : (
        <ul className="divide-y divide-neutral-900">
          {here.files.map((file) => (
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
    </section>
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
        {file.readable && !file.encrypted && <PanelButton onClick={onRead}>Read</PanelButton>}
        {file.readable && !file.on_gateway && (
          <PanelButton onClick={() => onCommand(`cp ${file.path}`)}>
            Copy to your gateway
          </PanelButton>
        )}
        {root && (
          <AskFirst
            label="Destroy"
            question="Destroy it for good?"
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

/**
 * Contents is a file opened in the panel: what is in it, and for a record its
 * fields, each with a way to change it while the player holds root.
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
  // in it, or why it cannot be read, and for a record its fields.
  const text = paragraphs(preview.lines.filter((l) => l.kind !== 'head' && l.kind !== 'field'));
  const fields = preview.lines.filter((l) => l.kind === 'field').map(field);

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
      <pre className="text-xs whitespace-pre-wrap text-neutral-200">
        {text.map((line, i) => (
          <span key={i} className={line.kind === 'error' ? 'text-rose-400' : ''}>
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
        </dl>
      )}
      <div className="mt-2">
        <PanelButton onClick={onClose}>Close</PanelButton>
      </div>
    </div>
  );
}
