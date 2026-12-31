// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

// The browser's side of the API. Every call goes to the same origin and
// carries the session cookie, which the server sets and the page cannot read.

export type Registration = 'open' | 'invite' | 'closed';

export interface InstanceConfig {
  registration: Registration;
  /** version is the build that runs, as its image was tagged: `edge-ced17d8`, or `dev`. */
  version: string;
  /** source is where the source code of the running version can be had. */
  source: string;
}

export interface Line {
  text: string;
  /**
   * field is a field of a record, which a panel can offer to change; total is
   * what a record's fields come to — a transcript's average of the marks —
   * shown under them and never changed; row is a row of a table, kept on a
   * line of its own.
   */
  kind?: '' | 'head' | 'dim' | 'ok' | 'error' | 'field' | 'total' | 'row';
}

/**
 * Snapshot is the whole state, sent when the stream opens. Everything after
 * it arrives as a delta that names only what changed; `seq` numbers them all,
 * so a missing one is visible.
 */
export interface Snapshot {
  seq: number;
  account: { username: string };
  world_time: string;
  /** news is what is going on in the world, the same for every player. */
  news: News;
  run: RunState | null;
  /** ended is how the last run ended, while there is no run to play. */
  ended: EndedState | null;
}

/** EndedState is how the last run ended, and what it came to. */
export interface EndedState {
  /** reason says why, in the game's words; empty for a run that ended before reasons were kept. */
  reason: string;
  /** at is the world time the run ended. */
  at: string;
  reputation: number;
  contracts: number;
  paid: number;
  /** time_online is how long the run was played, written the way the game writes it. */
  time_online: string;
}

/** RunDelta is the run's state after something changed it. */
export interface RunDelta {
  seq: number;
  run: RunState | null;
}

/** WorldDelta is the clock the whole instance shares. */
export interface WorldDelta {
  seq: number;
  world_time: string;
}

/** NewsDelta is the news after something in it changed. */
export interface NewsDelta {
  seq: number;
  news: News;
}

/** News is what is going on in the world and what has been, the same for every player. */
export interface News {
  /** now is what is going on, what ends first at the top. */
  now: WorldEvent[];
  /** earlier is what has been, the newest first. */
  earlier: Headline[];
}

/** EventKind is the kind of something going on in the world. */
export type EventKind =
  'SECURITY_UPDATE' | 'MONITORING_DOWN' | 'RELAY_DOWN' | 'BOUNTY' | 'FACTION_WAR' | 'MANHUNT';

/** WorldEvent is something going on in the world: what it is, what it changes, and until when. */
export interface WorldEvent {
  id: number;
  kind: EventKind;
  title: string;
  text: string;
  /** until is when it ends, on the game's clock. */
  until: string;
  /** server is the server somebody pays for root on, whose address is in the news; null otherwise. */
  server: ServerRef | null;
}

/** Headline is a line of the news about what has been. */
export interface Headline {
  at: string;
  text: string;
}

/** RunNews is what the news means for the run. */
export interface RunNews {
  /** notes say what something going on is to the run, where there is anything to say. */
  notes: { event: number; text: string; kind: Line['kind'] }[];
  /** guards are the organisations on their guard against the run, and how much longer, in the game's time. */
  guards: { org: string; text: string; left: string }[];
}

/**
 * Mark is something going on at a server the run knows: the few words the map
 * writes beside its name, and the whole of it. A GUARD is its organisation on
 * its guard against the run.
 */
export interface Mark {
  kind: EventKind | 'GUARD';
  label: string;
  text: string;
}

/** TraceDelta is the live trace, or null once none runs. */
export interface TraceDelta {
  seq: number;
  trace: Trace | null;
}

/** Probing is AddressProbe at work: the server it looks at and how far it has got. */
export interface Probing {
  ip: string;
  name: string;
  /** progress is from 0 to 1, as the server reported it. */
  progress: number;
  /** queued is how many servers of a `probe all` wait after this one. */
  queued: number;
}

/** ProbeDelta is AddressProbe at work, or null once it is not. */
export interface ProbeDelta {
  seq: number;
  probe: Probing | null;
}

/** AlertDelta is something the game says of its own accord. */
export interface AlertDelta {
  seq: number;
  text: string;
  kind?: Line['kind'];
}

/** ConnectionDelta is where the player is connected, or null once nowhere. */
export interface ConnectionDelta {
  seq: number;
  connection: Connection | null;
}

/** ServerRef is a server as the player knows it: an address and a name. */
export interface ServerRef {
  ip: string;
  name: string;
}

/** KnownServer is a server the run has the address of. */
export interface KnownServer extends ServerRef {
  /** probe is what probing it showed, or null until it is probed. */
  probe: Probe | null;
  /** root says the run holds root on it. */
  root: boolean;
  /** public says it is a public service: open to read, and no relay for a break-in. */
  public: boolean;
  /** x and y are where it stands on the world map, each from 0 to 100. */
  x: number;
  y: number;
  /** down is how long it is down yet, in the game's time; absent while it is up. */
  down?: string;
  /** marks are what is going on there now, out of the ordinary; absent for nothing. */
  marks?: Mark[];
}

/**
 * Probe is what a probe shows of a server: its type, its security, and the
 * layers in front of it in the order they are opened, the monitor last. A
 * public service has none.
 */
export interface Probe {
  type: string;
  security: number;
  public: boolean;
  layers: string[];
}

/** Software is a program on the gateway. */
export interface Software {
  id: string;
  name: string;
  version: number;
  /** opens is the layer the program opens, empty for one that does something else. */
  opens: string;
  /** reach is the best-defended server this version works on, by security; 0 is every server. */
  reach: number;
  /**
   * usable marks the version `run` sets to work: the newest the gateway can
   * run, or the newest there is when it can run none.
   */
  usable: boolean;
}

/** TargetState is the server the player is connected to, as `ls` and `log` show it. */
export interface TargetState {
  ip: string;
  files: FileEntry[];
  /** log is what this run left in the server's log, or null without root. */
  log: LogLine[] | null;
  /** accounts are the accounts a bank's server holds, with root there; null anywhere else. */
  accounts: BankAccounts | null;
  /**
   * records are the criminal records the server keeps, or its backup of
   * them, with root there while the file listing them is on it; null
   * anywhere else.
   */
  records: CriminalRecords | null;
  /** staff are the people of the server the player may work on for its password, root or not. */
  staff?: StaffMember[];
}

/** StaffMember is somebody on the server, as social engineering sees them. */
export interface StaffMember {
  name: string;
  role: string;
  /** analyzed says the run has looked into them; what the look found and the chances follow it. */
  analyzed: boolean;
  personality?: string;
  weak?: string[];
  /** phish and pretext are the chance of each approach, in percent. */
  phish?: number;
  pretext?: number;
  /** silent is how long they will not talk to the player, absent when they will. */
  silent?: string;
}

/** CriminalRecords are a server's criminal records as a player with root there sees them. */
export interface CriminalRecords {
  /** file is the file that lists them. */
  file: string;
  /** backup says this is the copy on the backup, which keeper puts them back from a day after a change. */
  backup: boolean;
  /** keeper is the server that keeps them, and org whose they are. */
  keeper: string;
  org: string;
  list: CriminalRecord[];
}

/** CriminalRecord is one person's record as the run sees it on the server. */
export interface CriminalRecord {
  person: string;
  entries: string[];
  /** cleared says it is cleared here. */
  cleared: boolean;
  /** back is how long until the backup puts it back, on the server that keeps it; absent for one that stays cleared. */
  back?: string;
}

/** BankAccounts are a bank's accounts as a player with root there sees them. */
export interface BankAccounts {
  /** file is the list they are kept in. */
  file: string;
  list: CustomerAccount[];
}

/** CustomerAccount is an account a bank holds for one of its customers. */
export interface CustomerAccount {
  number: string;
  holder: string;
  /** holds is what it holds today, less what the run has taken. */
  holds: number;
  /** contracts are the player's contracts asking for money out of it. */
  contracts: {
    number: number;
    /** to is the client's own account. */
    to: string;
    client: string;
    amount: number;
    /** sent is what has reached the client's account since the contract was taken on. */
    sent: number;
  }[];
}

/** FileEntry is a file on the server the player is connected to. */
export interface FileEntry {
  path: string;
  size_mb: number;
  sensitive: boolean;
  encrypted: boolean;
  /** readable says the player may read it on this connection. */
  readable: boolean;
  /** on_gateway says a copy is on the player's gateway already. */
  on_gateway: boolean;
  /** replaced says that copy is a private key its administrator has replaced since. */
  replaced: boolean;
  /**
   * before_contract says that copy was taken before a contract the player
   * holds on the file was taken on: it does not count for it.
   */
  before_contract: boolean;
  /**
   * edited_at is when this run last wrote into a field of the record, null
   * for a record it never changed and for any other file.
   */
  edited_at: string | null;
  /** planted says it is evidence this run planted. */
  planted: boolean;
  /** decrypted says this run decrypted it, so that it reads plain now. */
  decrypted: boolean;
  /** student is whose transcript the file is, with root on the server; absent otherwise. */
  student?: string;
}

/** LogLine is one line of a server's log: one this run left, or somebody else's. */
export interface LogLine {
  /** number is the line's place in the log, the number `log edit` takes. */
  number: number;
  /** when is the world time the line was written. */
  when: string;
  action: string;
  /** from is where the line says it came from, now. */
  from: string;
  /**
   * state is what the line has become: 'stands' as written, 'deleted' where a
   * first LogWiper left its mark, 'ordinary' where a third left an entry of
   * the machine's own. A line the second cleared is not listed at all.
   */
  state: 'stands' | 'deleted' | 'ordinary';
  /** yours says the run left the line; any other is somebody else's. */
  yours: boolean;
  /** edited says the line shows it was edited: the first LogEditor's work. */
  edited: boolean;
}

/** Transfer is a copy on its way to the gateway. */
export interface Transfer {
  path: string;
  size_mb: number;
  left_seconds: number;
}

/** Layer is one of a server's defences, and whether it has been opened. */
export interface Layer {
  name: string;
  open: boolean;
  /** key, for a key layer, is whose private key it takes and the file it is. */
  key?: { admin: string; path: string };
  /** cipher, for an encrypted login still shut, is what it reads as and the wrong answers it takes. */
  cipher?: { text: string; left: number };
}

/** Tool is a program at work on the connection. */
export interface Tool {
  id: string;
  name: string;
  version: number;
  /** How far it has got, from 0 to 1. */
  progress: number;
  /** How long it has left at the share of the processor it is getting now. */
  left_seconds: number;
}

/**
 * Trace is how far the organisation has got in working out where the player
 * is. Without the TraceMeter the progress is rounded to quarters and the rest
 * is left out: the server decides what the page is allowed to know.
 */
export interface Trace {
  progress: number;
  exact: boolean;
  hop: number;
  hop_name: string;
  left_seconds: number;
  /**
   * walked is how many links back from the target the trace has come, as far
   * as the player may know: to the machine it stands on with the TraceMeter,
   * or the share of the way its quarters show without it.
   */
  walked: number;
}

/** Connection is the live connection, as the server reports it. */
export interface Connection {
  target: ServerRef;
  route: ServerRef[];
  state: 'CONNECTING' | 'CONNECTED';
  root: boolean;
  /** public says the target is a public service: open to read, and nothing there traces. */
  public: boolean;
  layers: Layer[];
  tools: Tool[];
  transfer: Transfer | null;
  /** services are what runs on the target, for a player with root there to stop; absent on a public service. */
  services?: { name: string; state: 'running' | 'stopping' | 'stopped' }[];
}

export interface RunState {
  reputation: number;
  exposure_seconds: number;
  balance: { clean: number; dirty: number };
  gateway: {
    cpu_mhz: number;
    ram_mb: number;
    modem_mbps: number;
    storage_mb: number;
    /** used_mb is the room on the disk the programs, the copies and the evidence take. */
    used_mb: number;
    nic_count: number;
    security: number;
  };
  software: Software[];
  // The servers the run has the address of.
  known: KnownServer[];
  route: ServerRef[];
  connection: Connection | null;
  trace: Trace | null;
  /** target is the server the player is on, once the connection is up. */
  target: TargetState | null;
  /** contracts are the board and the player's own, or null before anybody looked at the board. */
  contracts: Contract[] | null;
  accounts: BankAccount[];
  /** money is what `bank` says of dirty money beside the accounts. */
  money: Money;
  shop: ShopItem[];
  /**
   * upgrades are the parts the shop sells bigger than the gateway's own,
   * smallest first: processors by MHz, memory by MB.
   */
  /**
   * upgrades are the parts the shop sells bigger than the gateway's own:
   * processors in MHz, memory and disks in MB, modems in Mbps, network
   * cards by how many.
   */
  upgrades: {
    cpu: Part[];
    ram: Part[];
    disk: Part[];
    modem: Part[];
    nic: Part[];
  };
  /** gateway_at is where the run's gateway stands on the world map. */
  gateway_at: { x: number; y: number };
  /** gateway_files are the copies on the gateway, as `gateway` lists them. */
  gateway_files: GatewayFile[];
  /**
   * investigations are the walks following the run's break-ins, for a run
   * with the Informant; null without it.
   */
  investigations: Investigation[] | null;
  /** probe is AddressProbe at work, or null. */
  probe: Probing | null;
  /** record is the agent's own record, once the police have booked them; null before. */
  record: OwnRecord | null;
  /** factions are the four factions as they see the run. */
  factions: Faction[];
  /** faction_kept is how many offers on the board the hostile factions keep from the run. */
  faction_kept: number;
  /** news is what the news means for the run. */
  news: RunNews;
}

/**
 * Part is a model of a part the shop sells, at what it costs the run: price,
 * or clean paid in clean money alone when the factions take something off
 * that.
 */
export interface Part {
  size: number;
  price: number;
  clean?: number;
}

/**
 * Faction is how a faction sees the agent: the standing, from -100 to +100,
 * what it comes to, and what it does to them now, empty for nothing.
 */
export interface Faction {
  name: string;
  standing: number;
  relation: 'hostile' | 'neutral' | 'friendly' | 'allied';
  does: string;
}

/**
 * OwnRecord is the agent's own record: where it is kept, every entry and where
 * it stands on the records terminal, and what the entries that stand cost —
 * how much less a contract taken on pays, in percent, and how many offers on
 * the board they keep from the agent. prison is how many entries are prison.
 */
export interface OwnRecord {
  keeper: string;
  org: string;
  address: string;
  entries: OwnEntry[];
  standing: number;
  prison: number;
  cut: number;
  kept: number;
}

/**
 * OwnEntry is an entry of the agent's own record. cleared says it is cleared
 * on the records terminal, and back how long until the archive puts it back
 * there; absent for one cleared for good.
 */
export interface OwnEntry {
  text: string;
  cleared: boolean;
  back?: string;
}

/**
 * Contract is a contract as the board shows it. An offer carries only what
 * the board prints; the address and the time left come with taking it on.
 */
export interface Contract {
  /** number is the contract's number for `mission accept <#>` and the rest. */
  number: number;
  /** kind is the kind of work, for a contract that is the player's: a TRACE_HACK is handed in with the address the visitor came from. */
  kind?: string;
  work: string;
  target: string;
  reward: number;
  /** reputation is what the contract asks of the player's name. */
  reputation: number;
  yours: boolean;
  address?: string;
  left?: string;
  /** person is who a contract to frame somebody is against. */
  person?: string;
  /** evidence is what the client sent with a contract to frame somebody. */
  evidence?: Evidence;
}

/** Evidence is a piece a client sent with a contract to frame somebody. */
export interface Evidence {
  name: string;
  size_mb: number;
  /** held says a copy is on the player's gateway, not planted yet. */
  held: boolean;
  /** price is what another copy costs, once none is held. */
  price: number;
}

/** Investigation is a walk following one of the run's break-ins, as the Informant tells it. */
export interface Investigation {
  /** by is the server whose log the walk set out from. */
  by: string;
  /** reach is how far back along the route it has come; the second version tells it. */
  reach: { passed: number; relays: number } | null;
}

/** GatewayFile is a copy on the player's gateway, and where it was taken from. */
export interface GatewayFile {
  path: string;
  size_mb: number;
  from: string;
  /** from_ip tells two copies of the same path apart. */
  from_ip: string;
  /** opens, for a copy of a private key, names the server it is the key to. */
  opens: string;
  /** key_left is how long the key still opens it for, in the game's time; empty once replaced. */
  key_left: string;
}

/** Money is what `bank` says of dirty money beside the accounts. */
export interface Money {
  /** attention is the bank's attention to the dirty money spent, as `bank` says it; empty when it says nothing. */
  attention: string;
  /** laundering is the money being laundered, oldest first; left is in the game's time. */
  laundering: { amount: number; back: number; left: string }[];
  /** fee is the share laundering keeps, in percent, and time how long it takes, in the game's time. */
  fee: number;
  time: string;
}

/** BankAccount is one of the run's accounts. */
export interface BankAccount {
  bank: string;
  clean: number;
  dirty: number;
  primary: boolean;
}

/** ShopItem is a program as the shop sells it to this run. */
export interface ShopItem {
  id: string;
  name: string;
  description: string;
  /** owned is the newest version the player has, 0 for none. */
  owned: number;
  /**
   * owned_about is what sets the version owned apart, as the shop says it:
   * what it does, how far it reaches, what it needs. It is empty for a
   * program with nothing to tell its versions apart.
   */
  owned_about: string;
  /**
   * for_sale are the newer versions, each with what it costs the run and what
   * sets it apart: price, or clean paid in clean money alone when the factions
   * take something off that, or nothing at all when free — the universities'
   * one gift to an ally.
   */
  for_sale: { version: number; price: number; clean?: number; free?: boolean; about: string }[];
}

/** CommandInfo is how a command is written and what it needs, for the terminal's hints. */
export interface CommandInfo {
  name: string;
  usage: string;
  summary: string;
  needs: '' | 'run' | 'connection';
}

/** ApiError carries the server's own message, which is written for the player. */
export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiError';
    this.code = code;
    this.status = status;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined) headers.set('Content-Type', 'application/json');

  let response: Response;
  try {
    response = await fetch(path, { ...init, headers, credentials: 'same-origin' });
  } catch {
    throw new ApiError(0, 'offline', 'The server cannot be reached.');
  }
  const text = await response.text();
  const body: unknown = text ? JSON.parse(text) : {};
  if (!response.ok) {
    const e = body as { error?: string; message?: string };
    throw new ApiError(response.status, e.error ?? 'error', e.message ?? 'Something went wrong.');
  }
  return body as T;
}

export const api = {
  config: () => request<InstanceConfig>('/api/config'),

  session: () => request<{ username: string }>('/api/session'),

  commands: () => request<CommandInfo[]>('/api/commands'),

  challenge: () =>
    request<{ id: string; bits: number; min_age_ms: number }>('/api/auth/challenge', {
      method: 'POST',
      body: '{}',
    }),

  register: (body: {
    username: string;
    password: string;
    // The solved puzzle, which only an open instance asks for.
    challenge?: string;
    solution?: string;
    invite?: string;
    // What the hidden field holds: empty from a person, filled in by a bot,
    // which the server then refuses.
    website: string;
  }) =>
    request<{ username: string; recovery_codes: string[] }>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  login: (username: string, password: string) =>
    request<{ username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  recover: (username: string, code: string, password: string) =>
    request<{ username: string; codes_left: number }>('/api/auth/recover', {
      method: 'POST',
      body: JSON.stringify({ username, code, password }),
    }),

  /**
   * command sends one terminal line. The id is this command's own: if the
   * answer never arrives and the same id is sent again, the server replies
   * with what the first attempt did instead of running the line twice.
   */
  command: (line: string, clientCmdID: string) =>
    request<{ lines: Line[]; replayed?: boolean }>('/api/cmd', {
      method: 'POST',
      body: JSON.stringify({ line, client_cmd_id: clientCmdID }),
    }),
};

/**
 * solve finds the counter whose hash of `${id}:${counter}` starts with the
 * asked-for number of zero bits. It runs in the page because the work is the
 * point: a person waits a moment, a script that makes accounts in bulk pays
 * that moment every time.
 */
export async function solve(id: string, bits: number): Promise<string> {
  const encoder = new TextEncoder();
  for (let counter = 0; ; counter++) {
    const digest = new Uint8Array(
      await crypto.subtle.digest('SHA-256', encoder.encode(`${id}:${counter}`)),
    );
    if (leadingZeroBits(digest) >= bits) return String(counter);
  }
}

function leadingZeroBits(bytes: Uint8Array): number {
  let n = 0;
  for (const byte of bytes) {
    if (byte !== 0) return n + Math.clz32(byte) - 24;
    n += 8;
  }
  return n;
}
