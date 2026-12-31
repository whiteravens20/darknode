// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/whiteravens20/darknode/internal/legal"
	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Kinds of output line, which the terminal colours.
const (
	KindPlain = ""
	KindHead  = "head"
	KindDim   = "dim"
	KindOK    = "ok"
	KindError = "error"
	// KindField is a field of a record, which a panel can offer to edit.
	KindField = "field"
	// KindTotal is what a record's fields come to, which a panel shows under
	// them and nobody edits: a transcript's average of the marks.
	KindTotal = "total"
	// KindRow is a row of a table, under its heading: a panel keeps it on a
	// line of its own, as the terminal does.
	KindRow = "row"
)

// Line is one line of a command's output.
type Line struct {
	Text string `json:"text"`
	Kind string `json:"kind,omitempty"`
}

// Result is what a command printed, and whether it changed the player's
// state, in which case the server sends a new snapshot.
type Result struct {
	Lines   []Line
	Changed bool
}

// MaxLineLength is the longest command line accepted, in bytes.
const MaxLineLength = 1000

// ClientCommands are handled by the terminal itself and never reach the server.
var ClientCommands = []string{"clear", "history", "logout"}

// cmd is what a command is given: who typed it, the words after its name, and
// the state it said it needs.
type cmd struct {
	p    Player
	args []string
	// run is the player's active run, for a command that needs one.
	run *store.Run
	// conn is the live connection, for a command that needs one.
	conn *Connection
}

type command struct {
	name    string
	usage   string
	summary string
	// needRun loads the active run and refuses the command without one.
	needRun bool
	// needConn also requires a live connection. It implies needRun.
	needConn bool
	run      func(e *Env, ctx context.Context, c cmd) (Result, error)
}

var commands []command

// CommandInfo is what the browser is told about a command, so that it can
// complete a line and say what the line needs while it is typed. Whether the
// command may run is still decided here, when it arrives.
type CommandInfo struct {
	Name    string `json:"name"`
	Usage   string `json:"usage"`
	Summary string `json:"summary"`
	// Needs is "run" for a command that needs a run, "connection" for one
	// that needs a live connection as well, and empty for the rest.
	Needs string `json:"needs"`
}

// Commands lists the commands in the order `help` gives them.
func Commands() []CommandInfo {
	out := make([]CommandInfo, 0, len(commands))
	for _, c := range commands {
		info := CommandInfo{Name: c.name, Usage: c.usage, Summary: c.summary}
		switch {
		case c.needConn:
			info.Needs = "connection"
		case c.needRun:
			info.Needs = "run"
		}
		out = append(out, info)
	}
	return out
}

func init() {
	commands = []command{
		{name: "help", usage: "help", summary: "list the commands", run: (*Env).help},
		{name: "whoami", usage: "whoami", summary: "show your agent name", run: (*Env).whoami},
		{name: "status", usage: "status", summary: "your money, hardware and software", needRun: true, run: (*Env).status},
		{name: "servers", usage: "servers", summary: "the addresses you know", needRun: true, run: (*Env).servers},
		{name: "lookup", usage: "lookup <text>", summary: "find an address by name, or a name by address", needRun: true, run: (*Env).lookup},
		{name: "probe", usage: "probe <ip>|all|stop", summary: "see a server's type and defences before connecting", needRun: true, run: (*Env).probe},
		{name: "bounce", usage: "bounce …", summary: "build the route your connection takes", needRun: true, run: (*Env).bounce},
		{name: "connect", usage: "connect <ip>", summary: "connect to a server through your route", needRun: true, run: (*Env).connect},
		{name: "disconnect", usage: "disconnect", summary: "close the connection", needConn: true, run: (*Env).disconnect},
		{name: "links", usage: "links [page]", summary: "read the register (connect to it first)", needConn: true, run: (*Env).links},
		{name: "trace", usage: "trace", summary: "how far the trace on your connection has come", needRun: true, run: (*Env).traceCmd},
		{name: "log", usage: "log [wipe|edit <#> <ip>]", summary: "the log here: clear your lines, or change where one says it came from", needConn: true, run: (*Env).logCmd},
		{name: "ls", usage: "ls", summary: "the files on the server you are on", needConn: true, run: (*Env).ls},
		{name: "cat", usage: "cat <path>", summary: "read a file", needConn: true, run: (*Env).cat},
		{name: "decrypt", usage: "decrypt <path>", summary: "make an encrypted file readable", needConn: true, run: (*Env).decrypt},
		{name: "key", usage: "key <path>", summary: "load a private key from your gateway after the password", needConn: true, run: (*Env).keyCmd},
		{name: "cipher", usage: "cipher [plaintext]", summary: "the encrypted login here, and answering it", needConn: true, run: (*Env).cipherCmd},
		{name: "cp", usage: "cp <path>", summary: "copy a file to your gateway", needConn: true, run: (*Env).cp},
		{name: "rm", usage: "rm <path>", summary: "destroy a file", needConn: true, run: (*Env).rm},
		{name: "edit", usage: "edit <path> <field>=<value>", summary: "change a field of a record", needConn: true, run: (*Env).edit},
		{name: "plant", usage: "plant <evidence> <directory>", summary: "leave a client's evidence on the server", needConn: true, run: (*Env).plant},
		{name: "missions", usage: "missions", summary: "the contracts on the board and yours", needRun: true, run: (*Env).missions},
		{name: "mission", usage: "mission …", summary: "accept, submit or abandon a contract, or buy its evidence again", needRun: true, run: (*Env).missionCmd},
		{name: "factions", usage: "factions", summary: "how the four factions see you, and what it does", needRun: true, run: (*Env).factionsCmd},
		{name: "news", usage: "news", summary: "what is going on in the world, and what has been", run: (*Env).newsCmd},
		{name: "tools", usage: "tools", summary: "the programs on your gateway", needRun: true, run: (*Env).tools},
		{name: "gateway", usage: "gateway [rm <path> [address]]", summary: "the files on your gateway, and deleting one", needRun: true, run: (*Env).gateway},
		{name: "bank", usage: "bank [hack <account> <amount> [<client's account>]]", summary: "your accounts, or money taken out of somebody else's", needRun: true, run: (*Env).bank},
		{name: "launder", usage: "launder [<amount>]", summary: "dirty money turned clean, less a fee, after a while of play", needRun: true, run: (*Env).launder},
		{name: "social", usage: "social [analyze|phish|pretext <name>]", summary: "the staff of the server you are on, and working on them for its password", needRun: true, needConn: true, run: (*Env).social},
		{name: "record", usage: "record clear <person>", summary: "clear somebody's criminal record, with root", needRun: true, needConn: true, run: (*Env).record},
		{name: "services", usage: "services", summary: "what runs on the server you are on, for stopping it", needRun: true, needConn: true, run: (*Env).services},
		{name: "kill", usage: "kill <service>", summary: "stop a service; the server goes down with the last, for an hour", needRun: true, needConn: true, run: (*Env).kill},
		{name: "shop", usage: "shop [buy …]", summary: "the programs and hardware for sale, and buying them", needRun: true, run: (*Env).shop},
		{name: "run", usage: "run new|<program>", summary: "start a run, or set a program to work", run: (*Env).runCmd},
		{name: "stop", usage: "stop <program>", summary: "stop a program and free the processor", needConn: true, run: (*Env).stop},
		{name: "about", usage: "about", summary: "licence, source code and credits", run: (*Env).about},
	}
}

// Execute runs one command line for the player.
func (e *Env) Execute(ctx context.Context, p Player, line string) (Result, error) {
	if len(line) > MaxLineLength {
		return errorResult("That line is too long."), nil
	}
	args, err := Tokenize(line)
	if errors.Is(err, ErrUnclosedQuote) {
		return errorResult("A quote is not closed."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if len(args) == 0 {
		return Result{}, nil
	}
	name := strings.ToLower(args[0])
	for _, c := range ClientCommands {
		if name == c {
			return errorResult(fmt.Sprintf("%q is handled by your terminal.", name)), nil
		}
	}
	turn := e.turn(p.AccountID)
	turn.Lock()
	defer turn.Unlock()
	for _, c := range commands {
		if c.name != name {
			continue
		}
		call := cmd{p: p, args: args[1:]}
		if c.needRun || c.needConn {
			r, err := e.Store.ActiveRun(ctx, p.AccountID)
			if err != nil {
				return Result{}, err
			}
			if r == nil {
				return errorResult("You have no active run. Type `run new` to start one."), nil
			}
			call.run = r
		}
		if c.needConn {
			live, err := e.live()
			if err != nil {
				return Result{}, err
			}
			call.conn = live.Connection(p.AccountID)
			if call.conn == nil {
				return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
			}
		}
		return c.run(e, ctx, call)
	}
	return errorResult(fmt.Sprintf("Unknown command %q. Type `help` for the list.", args[0])), nil
}

// live returns the simulation loop, which holds the route and the connection.
// A served instance always has one; a game built without one cannot connect.
func (e *Env) live() (*Engine, error) {
	if e.Engine == nil {
		return nil, errors.New("the game is running without a simulation loop")
	}
	return e.Engine, nil
}

func (e *Env) help(_ context.Context, _ cmd) (Result, error) {
	r := Result{Lines: []Line{{Text: "COMMANDS", Kind: KindHead}}}
	var rows [][]string
	for _, c := range commands {
		rows = append(rows, []string{c.usage, c.summary})
	}
	rows = append(rows,
		[]string{"clear", "clear the screen"},
		[]string{"history", "the commands you typed"},
		[]string{"logout", "sign out"},
	)
	for _, t := range columns(rows) {
		r.Lines = append(r.Lines, Line{Text: t})
	}
	return r, nil
}

func (e *Env) whoami(_ context.Context, c cmd) (Result, error) {
	return Result{Lines: []Line{{Text: "Agent " + c.p.Username}}}, nil
}

func (e *Env) status(ctx context.Context, c cmd) (Result, error) {
	s, err := e.Snapshot(ctx, c.p)
	if err != nil {
		return Result{}, err
	}
	run := s.Run
	if run == nil {
		return errorResult("You have no active run. Type `run new` to start one."), nil
	}
	g := run.Gateway
	var sw []string
	for _, x := range run.Software {
		sw = append(sw, fmt.Sprintf("%s v%d", x.Name, x.Version))
	}
	if len(sw) == 0 {
		sw = []string{"none"}
	}
	row := func(label, value string) Line { return Line{Text: fmt.Sprintf("  %-11s %s", label, value)} }
	lines := []Line{
		{Text: "STATUS", Kind: KindHead},
		row("Agent", c.p.Username),
		row("World time", FormatWorldTime(s.WorldTime)),
		row("Time online", FormatGameDuration(run.ExposureSeconds)),
		row("Balance", fmt.Sprintf("%s clean, %s dirty", dollars(run.Balance.Clean), dollars(run.Balance.Dirty))),
		row("Reputation", fmt.Sprint(run.Reputation)),
		row("Gateway", fmt.Sprintf("CPU %.1f GHz, RAM %d GB, modem %s, storage %s (%s used), %d NIC, security %d",
			float64(g.CPUMHz)/1000, g.RAMMB/1024, formatSpeed(g.ModemMbps), formatSize(g.StorageMB), formatSize(g.UsedMB),
			g.NICCount, g.Security)),
		row("Software", strings.Join(sw, ", ")),
		row("Links", fmt.Sprintf("%d known servers; type `servers`", len(run.Known))),
		row("Route", routeText(run.Route)),
	}
	if conn := run.Connection; conn != nil {
		access := "no root"
		if conn.Root {
			access = "root"
		}
		lines = append(lines, row("Connection",
			fmt.Sprintf("%s (%s) — %s, %s", conn.Target.Name, conn.Target.IP, strings.ToLower(conn.State), access)))
		if len(conn.Layers) > 0 {
			var layers []string
			for _, l := range conn.Layers {
				state := "closed"
				if l.Open {
					state = "open"
				}
				layers = append(layers, fmt.Sprintf("%s %s", l.Name, state))
			}
			lines = append(lines, row("Layers", strings.Join(layers, ", ")))
		}
		for _, tool := range conn.Tools {
			lines = append(lines, row("Running",
				fmt.Sprintf("%s v%d — %.0f%%, about %.1f s left", tool.Name, tool.Version, tool.Progress*100, tool.Left)))
		}
	} else {
		lines = append(lines, row("Connection", "none"))
	}
	var onGateway []string
	if taken, err := e.gatewayFiles(ctx, c.run); err == nil {
		for _, f := range taken {
			onGateway = append(onGateway, f.Path)
		}
	}
	if held, err := e.evidenceHeld(ctx, c.run); err == nil {
		for _, h := range held {
			onGateway = append(onGateway, h.evidence.Name+" (evidence)")
		}
	}
	if len(onGateway) > 0 {
		lines = append(lines, row("On gateway", strings.Join(onGateway, ", ")))
	}
	if views, err := e.investigationViews(ctx, c.run); err == nil && views != nil {
		if len(views) == 0 {
			lines = append(lines, row("Informant", "nobody is looking into you"))
		}
		for _, v := range views {
			lines = append(lines, row("Informant", investigationText(v)))
		}
	}
	if tr := run.Trace; tr != nil {
		if tr.Exact {
			lines = append(lines, row("Trace",
				fmt.Sprintf("%.1f%%, on %s, %.1f s from your gateway", tr.Progress*100, tr.HopName, tr.Left)))
		} else {
			lines = append(lines, row("Trace", fmt.Sprintf("somewhere past %.0f%%", tr.Progress*100)))
		}
	}
	return Result{Lines: lines}, nil
}

// routeText writes a route the way a player reads it.
func routeText(route []ServerView) string {
	if len(route) == 0 {
		return "straight at the target, no relays"
	}
	names := make([]string, 0, len(route))
	for _, s := range route {
		names = append(names, s.IP)
	}
	return fmt.Sprintf("%d relay(s): %s", len(route), strings.Join(names, " → "))
}

func (e *Env) servers(ctx context.Context, c cmd) (Result, error) {
	down, err := e.downNow(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	paid, err := e.bountiesPaid(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	var rows [][]string
	for _, k := range e.knownViews(c.run, down, paid) {
		known := "not probed"
		if p := k.Probe; p != nil {
			known = fmt.Sprintf("%s, security %d, %s", p.Type, p.Security, p.layersText())
		}
		if k.Root {
			known += fmt.Sprintf(" — you hold root here, %s of play left", FormatGameDuration(rootLeft(c.run, k.server)))
		}
		if k.Down != "" {
			known += fmt.Sprintf(" — down, back in %s, recovery in progress by sysadmin", k.Down)
		}
		for _, m := range k.Marks {
			known += " — " + m.Label
		}
		rows = append(rows, []string{k.IP, k.Name, known})
	}
	out := Result{Lines: tableLines([]string{"ADDRESS", "NAME", "WHAT YOU KNOW OF IT"}, KindHead, rows)}
	out.Lines = append(out.Lines, Line{Text: "  `probe <ip>` tells you what stands in the way.", Kind: KindDim})
	return out, nil
}

// probeTool is the program that lookup and probe need.
const probeTool = "address_probe"

// hasTool reports whether the run has the program installed.
func hasTool(run *store.Run, id string) bool {
	for _, i := range run.Software {
		if i.Software == id {
			return true
		}
	}
	return false
}

// usableVersion is the newest version of a program the run has that its
// gateway can run: a version bought ahead of the processor or the memory it
// needs does not stop the one before it from working. When the gateway can
// run none, it is the newest the run has, for the refusal to name; 0 for a
// program the run does not have.
func usableVersion(run *store.Run, sw *world.Software) int {
	usable := 0
	for _, i := range run.Software {
		if i.Software != sw.ID || i.Version <= usable {
			continue
		}
		if v, ok := sw.Version(i.Version); ok && v.CPUMHz <= run.Gateway.CPUMHz && v.RAMMB <= run.Gateway.RAMMB {
			usable = i.Version
		}
	}
	if usable == 0 {
		return toolVersion(run, sw.ID)
	}
	return usable
}

// cannotRun says what a version of a program needs that the gateway lacks.
func cannotRun(g store.Gateway, sw *world.Software, version int) string {
	v, _ := sw.Version(version)
	if v.CPUMHz > g.CPUMHz {
		return fmt.Sprintf("it needs a %s processor.", ghz(v.CPUMHz))
	}
	return fmt.Sprintf("it needs %s of memory.", gb(v.RAMMB))
}

// missingTool is the one wording for a command whose program the player does
// not have, and for one whose program the world's shop does not sell, which
// is not sent to look for it there.
func (e *Env) missingTool(id string) Result {
	sw, ok := e.World.SoftwareByID(id)
	if !ok {
		return errorResult("That needs a program the shop does not sell.")
	}
	return errorResult(fmt.Sprintf("That needs %s, which you do not have. The shop sells it.", sw.Name))
}

func (e *Env) lookup(_ context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: lookup <text>"), nil
	}
	if !hasTool(c.run, probeTool) {
		return e.missingTool(probeTool), nil
	}
	query := strings.ToLower(c.args[0])

	// The register knows every organisation; an address, though, is only
	// given for one this run already has.
	out := Result{}
	for _, k := range c.run.Known {
		s, ok := e.World.ServerByID(k.Server)
		if !ok {
			continue
		}
		if strings.Contains(strings.ToLower(s.Name), query) || strings.Contains(s.IP.String(), query) ||
			strings.Contains(strings.ToLower(s.Org.Name), query) {
			out.Lines = append(out.Lines, Line{Text: fmt.Sprintf("  %-16s %s", s.IP, s.Name)})
		}
	}
	if len(out.Lines) > 0 {
		return out, nil
	}
	for _, org := range e.World.Orgs {
		if strings.Contains(strings.ToLower(org.Name), query) {
			return Result{Lines: []Line{
				{Text: fmt.Sprintf("The register has %s, but you do not have its address.", org.Name)},
				{Text: "Addresses come from contracts and from what you read on other machines.", Kind: KindDim},
			}}, nil
		}
	}
	return errorResult(fmt.Sprintf("Nothing you know matches %q.", c.args[0])), nil
}

func (e *Env) probe(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: probe <ip>, probe all, or probe stop"), nil
	}
	if !hasTool(c.run, probeTool) {
		return e.missingTool(probeTool), nil
	}
	// A server that is down answers no probe.
	down, err := e.downNow(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	switch strings.ToLower(c.args[0]) {
	case "stop":
		left, err := live.StopProbe(c.p.AccountID)
		if errors.Is(err, ErrProbeIdle) {
			return errorResult("AddressProbe is not looking at anything."), nil
		}
		lines := []Line{{Text: "AddressProbe stopped.", Kind: KindOK}}
		if left > 1 {
			lines = append(lines, Line{Text: fmt.Sprintf("  %d address(es) left unprobed.", left), Kind: KindDim})
		}
		return Result{Lines: lines}, nil
	case "all":
		if toolVersion(c.run, probeTool) < 2 {
			return errorResult("Going through every address takes AddressProbe v2. `shop` sells it."), nil
		}
		var servers []*world.Server
		for _, s := range e.World.Servers {
			for _, k := range c.run.Known {
				if k.Server == s.ID && !k.Probed && down[s.ID] <= 0 {
					servers = append(servers, s)
				}
			}
		}
		if len(servers) == 0 {
			return Result{Lines: []Line{{Text: "Every address you know has been probed.", Kind: KindOK}}}, nil
		}
		if err := live.StartProbe(c.p.AccountID, c.run.ID, servers); errors.Is(err, ErrProbeBusy) {
			return e.probeBusy(live, c.p.AccountID), nil
		}
		return Result{Lines: []Line{{
			Text: fmt.Sprintf("AddressProbe v2 is going through %d address(es) you have not probed, one after another — about %s.",
				len(servers), roundSeconds(time.Duration(len(servers))*ProbeTime)),
			Kind: KindOK,
		}}}, nil
	}
	s, out := e.knownServer(c.run, c.args[0])
	if s == nil {
		return out, nil
	}
	if left := down[s.ID]; left > 0 {
		return e.downAnswer(s, left), nil
	}
	if err := live.StartProbe(c.p.AccountID, c.run.ID, []*world.Server{s}); errors.Is(err, ErrProbeBusy) {
		return e.probeBusy(live, c.p.AccountID), nil
	}
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("AddressProbe is looking at %s (%s) — about %s.", s.Name, s.IP, roundSeconds(ProbeTime)),
		Kind: KindOK,
	}}}, nil
}

// probeBusy is the answer to a probe while AddressProbe looks at something
// else: it looks at one server at a time.
func (e *Env) probeBusy(live *Engine, account int64) Result {
	if v := live.ProbingView(account); v != nil {
		return errorResult(fmt.Sprintf("AddressProbe is looking at %s (%s). Wait for it, or `probe stop`.", v.Name, v.IP))
	}
	return errorResult("AddressProbe is busy. Wait for it, or `probe stop`.")
}

// knownServer resolves an address the player typed to a server the run knows.
// The answer for an address that is not in the world and for one the run has
// never heard of is the same, so probing cannot be used to map the catalogue.
func (e *Env) knownServer(run *store.Run, text string) (*world.Server, Result) {
	ip, ok := addr(text)
	if !ok {
		return nil, errorResult(fmt.Sprintf("%q is not an address.", text))
	}
	s, found := e.World.ServerByIP(ip)
	if !found || !run.Knows(s.ID) {
		return nil, errorResult("You do not know that address. `servers` lists the ones you have.")
	}
	return s, Result{}
}

func (e *Env) bounce(_ context.Context, c cmd) (Result, error) {
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	action := "list"
	if len(c.args) > 0 {
		action = strings.ToLower(c.args[0])
	}
	switch action {
	case "list":
		route := serverViews(live.Route(c.p.AccountID))
		lines := []Line{{Text: "ROUTE", Kind: KindHead}, {Text: "  " + routeText(route)}}
		lines = append(lines, Line{
			Text: fmt.Sprintf("  Your gateway has %d network card(s), so at most %d relay(s).",
				c.run.Gateway.NICCount, c.run.Gateway.NICCount),
			Kind: KindDim,
		})
		return Result{Lines: lines}, nil

	case "clear":
		live.ClearRoute(c.p.AccountID)
		return Result{Changed: true, Lines: []Line{{Text: "Route cleared.", Kind: KindOK}}}, nil

	case "add":
		if len(c.args) != 2 {
			return errorResult("Usage: bounce add <ip>"), nil
		}
		relay, out := e.knownServer(c.run, c.args[1])
		if relay == nil {
			return out, nil
		}
		switch err := live.AddRelay(c.p.AccountID, relay, c.run.Gateway.NICCount); {
		case errors.Is(err, ErrPublicRelay):
			return errorResult("A public service will not pass a break-in through. Use an ISP or a university."), nil
		case errors.Is(err, ErrRelayAlreadyOnIt):
			return errorResult("That relay is already on the route."), nil
		case errors.Is(err, ErrRouteFull):
			return errorResult(fmt.Sprintf("Your gateway has %d network card(s); that is the longest route it can hold.",
				c.run.Gateway.NICCount)), nil
		case err != nil:
			return Result{}, err
		}
		route := serverViews(live.Route(c.p.AccountID))
		return Result{Changed: true, Lines: []Line{
			{Text: fmt.Sprintf("%s added to the route.", relay.Name), Kind: KindOK},
			{Text: "  " + routeText(route)},
		}}, nil

	default:
		return errorResult("Usage: bounce list | bounce add <ip> | bounce clear"), nil
	}
}

func (e *Env) connect(ctx context.Context, c cmd) (Result, error) {
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	if len(c.args) != 1 {
		return errorResult("Usage: connect <ip>"), nil
	}
	target, out := e.knownServer(c.run, c.args[0])
	if target == nil {
		return out, nil
	}
	// A server that is down answers nothing, and a route through one
	// carries nothing.
	down, err := e.downNow(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	for _, s := range append(live.Route(c.p.AccountID), target) {
		if left := down[s.ID]; left > 0 {
			return e.downAnswer(s, left), nil
		}
	}
	conn, err := live.Connect(c.p.AccountID, target, c.run)
	if err == nil && target.Encryption {
		// An encrypted login is traced from the first moment.
		live.ArmTrace(c.p.AccountID, c.run)
	}
	switch {
	case errors.Is(err, ErrAlreadyConnected):
		return errorResult("You are connected to something already. `disconnect` first."), nil
	case errors.Is(err, ErrTargetIsOnTheRoute):
		return errorResult("That server is a relay on your own route. `bounce clear` and build it again."), nil
	case errors.Is(err, ErrRouteFull):
		return errorResult("Your route is longer than your gateway's network cards allow."), nil
	case err != nil:
		return Result{}, err
	}

	// Every node of the route writes down where the traffic came from. That
	// is what an investigation reads, and what `log wipe` is for.
	if entries := connectionLogs(conn, e.Clock.Now(e.Now())); len(entries) > 0 {
		if err := e.Store.AddLogs(ctx, c.run.ID, entries); err != nil {
			return Result{}, err
		}
	}

	lines := []Line{{Text: fmt.Sprintf("Connecting to %s (%s)…", target.Name, target.IP)}}
	if len(conn.Route) > 0 {
		lines = append(lines, Line{Text: "  " + routeText(serverViews(conn.Route)), Kind: KindDim})
	}
	going, err := e.marksAt(ctx, c.run, target)
	if err != nil {
		return Result{}, err
	}
	lines = append(lines, going...)
	if target.Type().Public() {
		lines = append(lines, Line{
			Text: "Connected. It is a public service: what it publishes is open to read, and nothing here traces you.",
			Kind: KindOK,
		}, Line{
			Text: "  What it keeps to itself is still behind root, like anywhere else.",
			Kind: KindDim,
		})
		// A public service is up at once, so its files go out now; any other
		// server's go out when the loop has finished the handshake.
		return Result{Changed: true, Lines: lines}, nil
	}
	if conn.Root {
		// Root won earlier outlives the connection, and it is all that
		// reading, copying and the rest ask for — the log included, whose
		// servers are noted.
		entries, err := e.logOn(ctx, c.run, target)
		if err != nil {
			return Result{}, err
		}
		noted, err := e.noteAddresses(ctx, c.run, entries)
		if err != nil {
			return Result{}, err
		}
		lines = append(append(lines,
			Line{Text: fmt.Sprintf("Connected. You hold root here still, %s of play left.",
				FormatGameDuration(rootLeft(c.run, target.ID))), Kind: KindOK},
			Line{Text: "  `ls` lists what is here.", Kind: KindDim}), noted...)
		// Somebody may be paying for root here since it was won.
		bounty, err := e.collectBounty(ctx, c.run.ID, target.ID)
		if err != nil {
			return Result{}, err
		}
		if bounty != "" {
			lines = append(lines, Line{Text: bounty, Kind: KindOK})
		}
		return Result{Changed: len(noted) > 0 || bounty != "", Lines: lines}, nil
	}
	lines = append(lines,
		Line{Text: fmt.Sprintf("Connected without root. In the way: %s.", probeView(target).layersText()), Kind: KindOK},
		Line{Text: "  `tools` lists what you can set against it, outermost layer first.", Kind: KindDim})
	if target.Encryption {
		lines = append(lines, Line{
			Text: "  The login is encrypted, and the trace runs from now. `cipher` shows it.", Kind: KindDim,
		})
	}
	return Result{Lines: lines}, nil
}

func (e *Env) disconnect(ctx context.Context, c cmd) (Result, error) {
	return e.leave(ctx, c, "")
}

// leave closes the player's connection — the player's doing, or the
// server's, which says why — and hands what was left in the logs to whoever
// reads them.
func (e *Env) leave(ctx context.Context, c cmd, why string) (Result, error) {
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	conn, err := live.Disconnect(c.p.AccountID)
	if errors.Is(err, ErrNoConnection) {
		return errorResult("You are not connected to anything."), nil
	}
	if err != nil {
		return Result{}, err
	}
	// What was left in the logs is now somebody else's problem to read. The
	// player is told nothing about it: that is what clearing a log buys.
	if _, err := e.OpenInvestigation(ctx, c.run, conn.Target, conn.Route); err != nil {
		return Result{}, err
	}

	lines := []Line{{Text: fmt.Sprintf("Disconnected from %s.", conn.Target.Name), Kind: KindOK}}
	if why != "" {
		lines = []Line{{Text: why, Kind: KindError}}
	}
	if !conn.Target.Type().Public() {
		lines = append(lines, Line{
			Text: "Anything you opened there is closed again; going back means opening it from the start.",
			Kind: KindDim,
		})
	}
	return Result{Changed: true, Lines: lines}, nil
}

// ls and cat are the two things root is for in this milestone: seeing what a
// server holds, and reading it. A public service is open to read without one,
// which is what makes the register and the handbook readable from the start.

func (e *Env) ls(ctx context.Context, c cmd) (Result, error) {
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	files, err := e.filesOn(ctx, c.run, c.conn.Target, c.conn.Root)
	if err != nil {
		return Result{}, err
	}
	if len(files) == 0 {
		return Result{Lines: []Line{{Text: "Nothing on this machine.", Kind: KindDim}}}, nil
	}
	var rows [][]string
	for _, f := range files {
		var marks []string
		if f.Sensitive {
			marks = append(marks, "sensitive")
		}
		if f.Encrypted {
			marks = append(marks, "encrypted")
		}
		if f.Decrypted {
			marks = append(marks, "decrypted by you")
		}
		if !f.Readable {
			marks = append(marks, "needs root")
		}
		switch {
		case f.OnGateway && f.Replaced:
			marks = append(marks, "on your gateway, replaced since")
		case f.OnGateway && f.BeforeContract:
			marks = append(marks, "on your gateway, taken before the contract")
		case f.OnGateway:
			marks = append(marks, "on your gateway")
		}
		if f.Planted {
			marks = append(marks, "planted by you")
		}
		what := "plain"
		if len(marks) > 0 {
			what = strings.Join(marks, ", ")
		}
		rows = append(rows, []string{f.Path, formatSize(f.SizeMB), what})
	}
	return Result{Lines: tableLines([]string{"PATH", "SIZE", "WHAT IT IS"}, KindHead, rows, 1)}, nil
}

func (e *Env) cat(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: cat <path>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	files, err := e.filesOnServer(ctx, c.run, c.conn.Target)
	if err != nil {
		return Result{}, err
	}
	for _, f := range files {
		if f.Path != c.args[0] {
			continue
		}
		if !e.mayRead(c.conn, f.File) {
			return errorResult("Not without root here. Open the password layer first."), nil
		}
		if f.Encrypted {
			return errorResult(fmt.Sprintf("The file is encrypted. `decrypt %s` sets a Decrypter to work on it.", f.Path)), nil
		}
		// Reading what needed root is an act against the server, so it is
		// one of the things that starts a trace. Reading what anybody may —
		// what a public service keeps open, what any server publishes under
		// /pub — is not: looking around is safe.
		written := false
		if !readable(c.conn.Target, false, f.File) {
			if live, err := e.live(); err == nil {
				live.ArmTrace(c.p.AccountID, c.run)
			}
			if err := e.logAct(ctx, c.run.ID, c.conn, ActionRead, f.Sensitive); err != nil {
				return Result{}, err
			}
			written = true
		}
		lines, err := e.fileLines(ctx, c.run, c.conn.Target, f.File)
		if err != nil {
			return Result{}, err
		}
		// A bank's list of accounts shows what each holds today.
		if a := c.conn.Target.Accounts; a != nil && f.Path == a.File {
			listed, err := e.accountLines(ctx, c.run, c.conn.Target)
			if err != nil {
				return Result{}, err
			}
			lines = append(lines, listed...)
		}
		// The index of a university's transcripts lists the students.
		if s := c.conn.Target; s.TranscriptIndex != "" && f.Path == s.TranscriptIndex {
			listed, err := e.indexLines(ctx, c.run, s)
			if err != nil {
				return Result{}, err
			}
			lines = append(lines, listed...)
		}
		// A list of criminal records, or the backup of one, shows where
		// each record stands in the run.
		if keeper, _ := recordsListed(c.conn.Target, f.Path); keeper != nil {
			listed, err := e.criminalLines(ctx, c.run, c.conn.Target)
			if err != nil {
				return Result{}, err
			}
			lines = append(lines, listed...)
		}
		// A file that names a machine gives its address: a staff list with
		// where people live is how an administrator's own machine is found.
		var noted []Line
		for _, s := range f.Reveals {
			if c.run.Knows(s.ID) {
				continue
			}
			if err := e.Store.LearnServer(ctx, c.run.ID, s.ID); err != nil {
				return Result{}, err
			}
			noted = append(noted, Line{Text: fmt.Sprintf("You note the address of %s: %s.", s.Name, s.IP), Kind: KindOK})
			written = true
		}
		// A read the server wrote down is a new line in its log, and an
		// address noted a new server in the list, which the panel shows.
		return Result{Changed: written, Lines: append(noted, lines...)}, nil
	}
	return errorResult(fmt.Sprintf("No file at %q. `ls` lists what is here.", c.args[0])), nil
}

// mayRead reports whether the player may read a file on the connection they
// have. A public service hands out what is not sensitive; everything else
// needs root, which is what the password layer gives.
func (e *Env) mayRead(conn *Connection, f world.File) bool {
	return readable(conn.Target, conn.Root, f)
}

func (e *Env) traceCmd(_ context.Context, c cmd) (Result, error) {
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	tr, exact := live.Trace(c.p.AccountID)
	if tr == nil {
		// Only the trace: an investigation after the player has left is
		// something only an Informant tells, and saying nobody is looking
		// would be a lie while one runs.
		return Result{Lines: []Line{
			{Text: "No trace on your connection.", Kind: KindOK},
			{Text: "  What an investigation does after you leave, only an Informant tells you.", Kind: KindDim},
		}}, nil
	}
	return Result{Lines: tr.lines(exact)}, nil
}

// registerPage is how many organisations one page of the register holds.
const registerPage = 10

func (e *Env) links(_ context.Context, c cmd) (Result, error) {
	if c.conn.Target.Type() != world.TypeInterNIC {
		return errorResult("The register is on the InterNIC machine; you are connected to something else."), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	page := 1
	if len(c.args) == 1 {
		n, err := strconv.Atoi(c.args[0])
		if err != nil || n < 1 {
			return errorResult("Usage: links [page]"), nil
		}
		page = n
	}
	pages := (len(e.World.Orgs) + registerPage - 1) / registerPage
	if page > pages {
		return errorResult(fmt.Sprintf("The register has %d page(s).", pages)), nil
	}

	// The register holds every organisation with an address; what it does not
	// hand out is the address itself, unless this run already has it.
	var rows [][]string
	for _, org := range e.World.Orgs[(page-1)*registerPage : min(page*registerPage, len(e.World.Orgs))] {
		address := "—"
		for _, s := range org.Servers {
			if c.run.Knows(s.ID) {
				address = s.IP.String()
				break
			}
		}
		rows = append(rows, []string{org.Name, address, string(org.Type)})
	}
	out := Result{Lines: []Line{{Text: fmt.Sprintf("THE REGISTER — page %d of %d", page, pages), Kind: KindHead}}}
	out.Lines = append(out.Lines, tableLines([]string{"ORGANISATION", "ADDRESS", "KIND"}, KindDim, rows)...)
	if page < pages {
		out.Lines = append(out.Lines, Line{Text: fmt.Sprintf("  `links %d` for the next page.", page+1), Kind: KindDim})
	}
	return out, nil
}

// newRunWord is the one word `run` does not read as the name of a program.
// The catalogue is not allowed to name a program after it, so the two uses of
// `run` can never collide.
const newRunWord = "new"

func (e *Env) tools(_ context.Context, c cmd) (Result, error) {
	var rows [][]string
	for _, i := range c.run.Software {
		sw, ok := e.World.SoftwareByID(i.Software)
		if !ok {
			continue // a program dropped from the catalogue since it was bought
		}
		name := fmt.Sprintf("%s v%d", sw.Name, i.Version)
		if v, ok := sw.Version(i.Version); ok && sw.Capped() {
			name += " " + reachText(v.Reach)
		}
		rows = append(rows, []string{sw.ID, name, sw.Description})
	}
	out := Result{Lines: tableLines([]string{"PROGRAM", "NAME", "WHAT IT DOES"}, KindHead, rows)}
	out.Lines = append(out.Lines,
		Line{Text: fmt.Sprintf("  At most %d run at once, and they share the processor: two take twice as long each.",
			maxParallel(c.run.Gateway)), Kind: KindDim},
		Line{Text: "  `run <program>` sets one to work on the server you are connected to.", Kind: KindDim},
	)
	return out, nil
}

// reachText says how far a version of a program that breaks a layer reaches,
// the way `tools` writes it beside the program's name.
func reachText(reach int) string {
	return "(" + reachPhrase(reach) + ")"
}

// reachPhrase is how far a version reaches, in words.
func reachPhrase(reach int) string {
	if reach == 0 {
		return "any security"
	}
	return fmt.Sprintf("up to security %d", reach)
}

func (e *Env) runCmd(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) == 0 {
		return errorResult("Usage: run new, or run <program>"), nil
	}
	if strings.ToLower(c.args[0]) == newRunWord {
		if len(c.args) != 1 {
			return errorResult("Usage: run new"), nil
		}
		err := e.StartRun(ctx, c.p)
		if errors.Is(err, store.ErrRunActive) {
			return errorResult("You already have an active run."), nil
		}
		if err != nil {
			return Result{}, err
		}
		return Result{Changed: true, Lines: []Line{
			{Text: "New run started. Your gateway is online.", Kind: KindOK},
			{Text: "  `status` shows what you have, `missions` what somebody will pay for.", Kind: KindDim},
			{Text: "  If this is your first run: the handbook is a machine like any other.", Kind: KindDim},
			{Text: "  `connect 10.0.0.2`, then `cat /help/start.txt`.", Kind: KindDim},
		}}, nil
	}
	return e.runTool(ctx, c)
}

// runTool sets a program to work on the server the player is connected to.
// It loads the run and the connection itself, because `run` is also how a run
// is started and so cannot ask the dispatcher for either.
func (e *Env) runTool(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: run <program>"), nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	run, err := e.Store.ActiveRun(ctx, c.p.AccountID)
	if err != nil {
		return Result{}, err
	}
	if run == nil {
		return errorResult("You have no active run. Type `run new` to start one."), nil
	}
	id := strings.ToLower(c.args[0])
	sw, ok := e.World.SoftwareByID(id)
	if !ok {
		return errorResult(fmt.Sprintf("No program is called %q. `tools` lists yours.", c.args[0])), nil
	}
	version := usableVersion(run, sw)
	if version == 0 {
		return e.missingTool(sw.ID), nil
	}
	if _, opens := toolLayer[sw.ID]; !opens {
		if line, used := toolCommand[sw.ID]; used {
			return errorResult(fmt.Sprintf("%s is not set to work with `run`: `%s` uses it.", sw.Name, line)), nil
		}
		return errorResult(fmt.Sprintf("%s is not run against a server: it works by itself.", sw.Name)), nil
	}

	tool, err := live.StartTool(c.p.AccountID, run, sw, version)
	switch {
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case errors.Is(err, ErrToolRunning):
		return errorResult(fmt.Sprintf("%s is already running here.", sw.Name)), nil
	case errors.Is(err, ErrLayerOpen):
		return errorResult(fmt.Sprintf("The %s layer is open already.", toolLayer[sw.ID])), nil
	case errors.Is(err, ErrLayerAbsent):
		return errorResult(fmt.Sprintf("This server has no %s layer.", toolLayer[sw.ID])), nil
	case errors.Is(err, ErrLayerOutOfOrder):
		conn := live.Connection(c.p.AccountID)
		if conn == nil {
			return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
		}
		return errorResult(fmt.Sprintf("Not yet: the %s layer is outside it and still closed.", conn.nextLayer())), nil
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.",
			maxParallel(run.Gateway))), nil
	case errors.Is(err, ErrNotEnoughCPU):
		return errorResult(fmt.Sprintf("%s needs a faster processor than this gateway has.", sw.Name)), nil
	case errors.Is(err, ErrNotEnoughRAM):
		return errorResult(fmt.Sprintf("%s needs more memory than this gateway has.", sw.Name)), nil
	case errors.Is(err, ErrToolTooWeak):
		// Beyond the reach, without saying by how much: the security level
		// is what a probe tells, not a refusal.
		v, _ := sw.Version(version)
		out := errorResult(fmt.Sprintf("%s v%d works on servers up to security %d, and this one is beyond it. `shop` sells versions that reach further.",
			sw.Name, version, v.Reach))
		if newer := toolVersion(run, sw.ID); newer > version {
			out.Lines = append(out.Lines, Line{
				Text: fmt.Sprintf("  You have v%d, but this gateway cannot run it: %s", newer, cannotRun(run.Gateway, sw, newer)),
				Kind: KindDim,
			})
		}
		return out, nil
	case errors.Is(err, ErrToolNotInstalled):
		return e.missingTool(sw.ID), nil
	case err != nil:
		return Result{}, err
	}

	conn := live.Connection(c.p.AccountID)
	if conn == nil {
		// The connection was cut between the start and now, and the program
		// went with it.
		return errorResult(fmt.Sprintf("Your connection was cut, and %s with it.", sw.Name)), nil
	}
	running := len(conn.tools)
	left := workTime(tool.work, run.Gateway.CPUMHz, running)
	lines := []Line{{
		Text: fmt.Sprintf("%s v%d running against %s — about %s.",
			sw.Name, tool.Version, conn.Target.Name, roundSeconds(left)),
		Kind: KindOK,
	}}
	if running > 1 {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  %d programs share the processor, so each takes %d times as long.", running, running),
			Kind: KindDim,
		})
	}
	return Result{Lines: lines}, nil
}

func (e *Env) stop(_ context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: stop <program>"), nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	id := strings.ToLower(c.args[0])
	if err := live.StopTool(c.p.AccountID, id); errors.Is(err, ErrToolNotRunning) {
		return errorResult("That program is not running here."), nil
	} else if err != nil {
		return Result{}, err
	}
	return Result{Lines: []Line{{
		Text: "Stopped. What it had done is lost; the processor is free again.",
		Kind: KindOK,
	}}}, nil
}

// roundSeconds writes a duration the way the terminal says it.
func roundSeconds(d time.Duration) string {
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func (e *Env) about(_ context.Context, _ cmd) (Result, error) {
	r := Result{}
	for _, l := range legal.Lines() {
		r.Lines = append(r.Lines, Line{Text: l})
	}
	return r, nil
}

func errorResult(msg string) Result {
	return Result{Lines: []Line{{Text: msg, Kind: KindError}}}
}

// ErrUnclosedQuote is returned by Tokenize for a line with an odd number of quotes.
var ErrUnclosedQuote = errors.New("unclosed quote")

// Tokenize splits a command line into words. Double quotes keep spaces inside
// one word; a backslash inside quotes escapes the next character.
func Tokenize(line string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord, quoted, escaped := false, false, false
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
			inWord = true
		case !quoted && (r == ' ' || r == '\t'):
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quoted {
		return nil, ErrUnclosedQuote
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}
