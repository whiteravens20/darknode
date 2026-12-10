// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { type ReactNode, useEffect, useRef, useState } from 'react';
import { ApiError, api, solve, type InstanceConfig } from './api';
import { Footer } from './Footer';
import { Icon, type IconName } from './icons/Icon';

type Mode = 'login' | 'register' | 'recover';

/** Puzzle is a challenge from the server, with the moment it arrived. */
interface Puzzle {
  id: string;
  bits: number;
  min_age_ms: number;
  received: number;
}

export function SignIn({
  config,
  onSignedIn,
}: {
  /** config is what the instance said about itself, or null when it could not be asked. */
  config: InstanceConfig | null;
  onSignedIn: (username: string) => void;
}) {
  const registration = config?.registration ?? 'open';
  const [mode, setMode] = useState<Mode>('login');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [invite, setInvite] = useState('');
  const [code, setCode] = useState('');
  const [trap, setTrap] = useState(''); // hidden; only a bot fills it in
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState('');
  const [codes, setCodes] = useState<string[] | null>(null);

  // The puzzle is asked for as soon as the registration form is opened, not
  // when it is sent. The server will not accept a solution that comes back
  // within a couple of seconds of handing the puzzle out, which is the point:
  // a person spends that time filling the form in. Asking at send time would
  // instead measure how fast the computer solves it, and turn away the quick
  // ones.
  //
  // Only an open instance hands puzzles out: an invite-only one takes the
  // invite in place of the puzzle, and asks for no puzzle at all.
  const challenge = useRef<Puzzle | null>(null);
  useEffect(() => {
    if (mode !== 'register' || registration !== 'open') return;
    let dropped = false;
    void api
      .challenge()
      .then((c) => {
        if (!dropped) challenge.current = { ...c, received: Date.now() };
      })
      .catch(() => {
        // The form still works: sending it asks for a puzzle then.
      });
    return () => {
      dropped = true;
    };
  }, [mode, registration]);

  /**
   * puzzle returns a solved puzzle, asking for a fresh one when there is
   * none, and waiting out the minimum age the server asks for.
   */
  async function puzzle(): Promise<{ challenge: string; solution: string }> {
    const c = challenge.current ?? { ...(await api.challenge()), received: Date.now() };
    challenge.current = null; // each puzzle is accepted once
    const solution = await solve(c.id, c.bits);
    const left = c.received + c.min_age_ms - Date.now();
    if (left > 0) await new Promise((done) => setTimeout(done, left));
    return { challenge: c.id, solution };
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setError('');
    try {
      if (mode === 'login') {
        setBusy('Signing in…');
        const { username: name } = await api.login(username, password);
        onSignedIn(name);
        return;
      }
      if (mode === 'recover') {
        setBusy('Checking…');
        const { username: name, codes_left } = await api.recover(username, code, password);
        setError('');
        alertCodesLeft(codes_left);
        onSignedIn(name);
        return;
      }
      setBusy('Creating the account…');
      const result = await register();
      setCodes(result.recovery_codes);
    } catch (e) {
      setError(
        e instanceof ApiError
          ? e.message
          : !window.isSecureContext
            ? 'A page served over plain HTTP cannot do this. Reach the instance over HTTPS, or through http://localhost.'
            : 'Something went wrong.',
      );
    } finally {
      setBusy(null);
    }
  }

  /**
   * register sends the form. A puzzle that expired while the form was open is
   * replaced and the form sent again, once, rather than shown as an error the
   * player can do nothing about.
   */
  async function register() {
    const send = async () =>
      api.register({
        username,
        password,
        ...(registration === 'open' ? await puzzle() : {}),
        ...(invite ? { invite } : {}),
        website: trap,
      });
    try {
      return await send();
    } catch (e) {
      if (e instanceof ApiError && e.code === 'pow') {
        challenge.current = null;
        return await send();
      }
      throw e;
    }
  }

  if (codes) {
    return <RecoveryCodes codes={codes} config={config} onDone={() => onSignedIn(username)} />;
  }

  const closed = mode === 'register' && registration === 'closed';

  return (
    <Backdrop config={config}>
      <div className="mx-auto grid w-full max-w-6xl flex-1 items-center gap-x-16 gap-y-10 px-6 py-12 lg:grid-cols-[1.15fr_1fr]">
        <section>
          <h1 className="flex items-center gap-3 text-2xl font-semibold tracking-tight text-neutral-50">
            <img src="/favicon.svg" alt="" width={40} height={40} className="rounded-xl" />
            DarkNode
          </h1>
          <p className="mt-8 max-w-xl text-4xl/tight font-semibold tracking-tight text-neutral-100 sm:text-5xl/tight">
            Break in, cover your tracks, <span className="text-emerald-300">outrun the trace.</span>
          </p>
          <p className="mt-4 max-w-lg text-base text-neutral-400">
            A self-hosted hacking simulator for the browser.
          </p>
          <p className="mt-6 flex max-w-lg gap-3 rounded-lg border border-amber-400/25 bg-amber-400/[0.07] px-4 py-3 text-sm/relaxed text-amber-100/80">
            <Icon name="alert-triangle" className="mt-0.5 size-[18px] text-amber-300" />
            <span>
              <strong className="font-semibold text-amber-200">
                Early development — not production ready.
              </strong>{' '}
              DarkNode is under active development and there is no release yet. The rules of the
              game and the data it keeps may change without notice, and the project has not had an
              independent security review.
            </span>
          </p>
          <ul className="mt-10 grid max-w-xl gap-x-8 gap-y-5 sm:grid-cols-2">
            {POINTS.map((point) => (
              <li key={point.title} className="flex gap-3">
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-emerald-400/20 bg-emerald-400/10 text-emerald-300">
                  <Icon name={point.icon} className="size-[18px]" />
                </span>
                <span>
                  <span className="block text-sm font-medium text-neutral-200">{point.title}</span>
                  <span className="block text-sm/snug text-neutral-500">{point.text}</span>
                </span>
              </li>
            ))}
          </ul>
          <p className="mt-10 text-xs text-neutral-600">Everything you break into is fiction.</p>
        </section>

        <section className="w-full max-w-md justify-self-center rounded-2xl border border-white/10 bg-neutral-900/70 p-6 shadow-2xl shadow-black/50 backdrop-blur-xl sm:p-8 lg:justify-self-end">
          <nav className="mb-6 grid grid-cols-3 gap-1 rounded-lg border border-white/5 bg-black/40 p-1 text-sm">
            {(['login', 'register', 'recover'] as Mode[]).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => {
                  setMode(m);
                  setError('');
                }}
                className={`rounded-md px-2 py-1.5 font-medium transition-colors ${
                  mode === m
                    ? 'bg-emerald-500/15 text-emerald-200 shadow-sm'
                    : 'text-neutral-400 hover:text-neutral-200'
                }`}
              >
                {m === 'login' ? 'Sign in' : m === 'register' ? 'New agent' : 'Lost password'}
              </button>
            ))}
          </nav>

          {!window.isSecureContext && (
            <p className="mb-5 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-sm text-amber-200">
              This instance is served over plain HTTP, and the browser will not let a page like that
              do the work a sign-up needs. Reach it over HTTPS, or through{' '}
              <code>http://localhost</code>.
            </p>
          )}

          {closed ? (
            <p className="rounded-lg border border-white/10 bg-black/30 p-4 text-sm text-neutral-300">
              This instance is not taking new agents. Ask whoever runs it for an account.
            </p>
          ) : (
            <form onSubmit={submit} className="flex flex-col gap-4">
              <Field
                label="Agent name"
                value={username}
                onChange={setUsername}
                autoComplete="username"
              />
              {mode === 'recover' && (
                <Field
                  label="Recovery code"
                  value={code}
                  onChange={setCode}
                  placeholder="XXXX-XXXX-XXXX"
                />
              )}
              <Field
                label={mode === 'login' ? 'Password' : 'New password'}
                value={password}
                onChange={setPassword}
                type="password"
                autoComplete={mode === 'login' ? 'current-password' : 'new-password'}
              />
              {mode === 'register' && registration === 'invite' && (
                <Field
                  label="Invite code"
                  value={invite}
                  onChange={setInvite}
                  placeholder="XXXX-XXXX-XXXX"
                />
              )}
              {mode === 'register' && (
                // The trap: nobody sees it, so only a bot fills it in. Its name
                // means nothing to a browser's autofill, and the data attributes
                // tell the common password managers to leave it alone, so that a
                // person's sign-up is never refused for what their tools typed.
                <input
                  aria-hidden
                  tabIndex={-1}
                  autoComplete="off"
                  name="dn-extra"
                  data-1p-ignore=""
                  data-lpignore="true"
                  data-bwignore="true"
                  data-form-type="other"
                  value={trap}
                  onChange={(e) => setTrap(e.target.value)}
                  className="absolute left-[-9999px] h-0 w-0"
                />
              )}

              {error && <p className="text-sm text-rose-400">{error}</p>}

              <button
                type="submit"
                disabled={busy !== null}
                className="mt-1 rounded-lg bg-emerald-400 px-4 py-2.5 text-sm font-semibold text-neutral-950 shadow-[0_0_24px_rgb(52_211_153/0.25)] transition-colors hover:bg-emerald-300 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-300 disabled:opacity-50"
              >
                {busy ??
                  (mode === 'login'
                    ? 'Sign in'
                    : mode === 'recover'
                      ? 'Set a new password'
                      : 'Create the account')}
              </button>
              {mode === 'register' && (
                <p className="text-xs/relaxed text-neutral-500">
                  No e-mail is asked for. You get recovery codes instead: keep them, they are the
                  only way back in.
                </p>
              )}
            </form>
          )}
        </section>
      </div>
    </Backdrop>
  );
}

/** What the game is about, in a few words each, beside the form. */
const POINTS: { icon: IconName; title: string; text: string }[] = [
  {
    icon: 'briefcase',
    title: 'Contracts',
    text: 'Take, change or destroy what you were paid to, or plant what a client hands you.',
  },
  {
    icon: 'route',
    title: 'A route through relays',
    text: 'And a trace that comes down it while you work.',
  },
  {
    icon: 'lock-open',
    title: 'Layers to open',
    text: 'One by one, with the software you buy.',
  },
  {
    icon: 'eraser',
    title: 'Logs on every hop',
    text: 'Clear them, before an investigation follows what you left behind.',
  },
];

/**
 * Backdrop is the dark of the page before the game: a faint grid, a route
 * across it and a gateway at its end, drawn for the look alone, with the
 * footer at the bottom.
 */
function Backdrop({ config, children }: { config: InstanceConfig | null; children: ReactNode }) {
  return (
    <div className="relative flex min-h-screen flex-col overflow-hidden">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 bg-[radial-gradient(60rem_40rem_at_15%_-10%,rgb(16_185_129/0.14),transparent_60%),radial-gradient(50rem_40rem_at_100%_110%,rgb(245_158_11/0.06),transparent_60%)]"
      />
      <svg
        aria-hidden
        viewBox="0 0 160 90"
        preserveAspectRatio="xMidYMid slice"
        className="pointer-events-none absolute inset-0 size-full opacity-50"
      >
        {Array.from({ length: 33 }, (_, i) => i * 5).map((at) => (
          <g key={at} className="stroke-white/[0.035]" strokeWidth={0.1}>
            <line x1={at} y1={0} x2={at} y2={90} />
            <line x1={0} y1={at} x2={160} y2={at} />
          </g>
        ))}
        <polyline
          points="12,82 36,76 58,84 85,73 113,80 146,66"
          fill="none"
          className="stroke-amber-300/30"
          strokeWidth={0.3}
          strokeDasharray="1.2 0.8"
        />
        {[
          [36, 76],
          [58, 84],
          [85, 73],
          [113, 80],
          [146, 66],
          [140, 12],
          [118, 30],
          [150, 40],
          [96, 88],
          [24, 88],
        ].map(([x, y]) => (
          <circle key={`${x},${y}`} cx={x} cy={y} r={0.7} className="fill-neutral-500/60" />
        ))}
        <circle
          cx={12}
          cy={82}
          r={2.6}
          className="fill-emerald-400/20 [transform-box:fill-box] origin-center motion-safe:animate-ping"
        />
        <rect x={11} y={81} width={2} height={2} rx={0.4} className="fill-emerald-400" />
      </svg>
      <div className="relative flex flex-1 flex-col">{children}</div>
      <div className="relative">
        <Footer config={config} />
      </div>
    </div>
  );
}

function RecoveryCodes({
  codes,
  config,
  onDone,
}: {
  codes: string[];
  config: InstanceConfig | null;
  onDone: () => void;
}) {
  const [kept, setKept] = useState(false);
  return (
    <Backdrop config={config}>
      <div className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center p-6">
        <div className="rounded-2xl border border-white/10 bg-neutral-900/70 p-6 shadow-2xl shadow-black/50 backdrop-blur-xl sm:p-8">
          <h2 className="text-xl font-semibold tracking-tight text-neutral-50">
            Your recovery codes
          </h2>
          <p className="mt-2 text-sm/relaxed text-neutral-400">
            Each code works once and sets a new password. They are shown now and never again, so
            write them down or save them somewhere safe.
          </p>
          <ul
            aria-label="Recovery codes"
            className="my-5 grid grid-cols-2 gap-2 rounded-lg border border-white/10 bg-black/40 p-4 font-mono text-sm text-emerald-100"
          >
            {codes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          <button
            type="button"
            onClick={() => navigator.clipboard?.writeText(codes.join('\n'))}
            className="mb-4 w-full rounded-lg border border-white/10 px-3 py-2 text-sm font-medium text-neutral-200 transition-colors hover:bg-white/5"
          >
            Copy them
          </button>
          <label className="mb-4 flex items-center gap-2 text-sm text-neutral-300">
            <input type="checkbox" checked={kept} onChange={(e) => setKept(e.target.checked)} />I
            have saved these codes.
          </label>
          <button
            type="button"
            disabled={!kept}
            onClick={onDone}
            className="w-full rounded-lg bg-emerald-400 px-4 py-2.5 text-sm font-semibold text-neutral-950 transition-colors hover:bg-emerald-300 disabled:opacity-40"
          >
            Start playing
          </button>
        </div>
      </div>
    </Backdrop>
  );
}

function alertCodesLeft(left: number) {
  if (left === 0) {
    window.alert('That was your last recovery code. Ask the operator for a new set.');
  }
}

function Field({
  label,
  value,
  onChange,
  type = 'text',
  autoComplete,
  placeholder,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  type?: string;
  autoComplete?: string;
  placeholder?: string;
}) {
  return (
    <label className="flex flex-col gap-1.5 text-xs font-medium text-neutral-400">
      {label}
      <input
        required
        type={type}
        value={value}
        placeholder={placeholder}
        autoComplete={autoComplete}
        onChange={(e) => onChange(e.target.value)}
        className="rounded-lg border border-white/10 bg-black/40 px-3 py-2.5 font-mono text-sm text-neutral-100 transition-colors outline-none placeholder:text-neutral-600 focus:border-emerald-500/60 focus:ring-2 focus:ring-emerald-500/20"
      />
    </label>
  );
}
