// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"errors"
	"math"
	"math/rand/v2"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Layer is one of the defences in front of a server.
type Layer string

// The layers, in the order they have to be opened. A monitor stands outside
// that order: it watches rather than blocks, and masking it is worth doing
// first because it is what makes a trace fast. An encrypted login comes
// before everything on the best-defended servers; a key comes after the
// password, on the servers that take one, and no program opens it.
const (
	LayerEncryption Layer = "encryption"
	LayerProxy      Layer = "proxy"
	LayerFirewall   Layer = "firewall"
	LayerPassword   Layer = "password"
	LayerKey        Layer = "key"
	LayerMonitor    Layer = "monitor"
)

// entryLayers are the layers that have to be opened in this order.
var entryLayers = []Layer{LayerEncryption, LayerProxy, LayerFirewall, LayerPassword, LayerKey}

// allLayers are every layer, in the order a server's are listed.
var allLayers = []Layer{LayerEncryption, LayerProxy, LayerFirewall, LayerPassword, LayerKey, LayerMonitor}

// toolLayer says which layer each program opens. A program that is not here
// does something else — copying a file, clearing a log — and is run the same
// way.
var toolLayer = map[string]Layer{
	"decipher":        LayerEncryption,
	"proxy_bypass":    LayerProxy,
	"firewall_bypass": LayerFirewall,
	"pass_breaker":    LayerPassword,
	"monitor_mask":    LayerMonitor,
}

// toolCommand is, for a program that opens no layer, the command that uses
// it, for `run` to point at. A program in neither map works by itself.
var toolCommand = map[string]string{
	probeTool:    "probe <ip>",
	logWiper:     "log wipe",
	logEditor:    "log edit <#> <ip>",
	fileCopier:   "cp <path>",
	fileShredder: "rm <path>",
	decrypter:    "decrypt <path>",
}

// Why a program is refused. The server decides every one of these.
var (
	ErrToolNotInstalled = errors.New("the gateway has no such program")
	ErrToolRunning      = errors.New("that program is already running here")
	ErrLayerOpen        = errors.New("that layer is open already")
	ErrLayerAbsent      = errors.New("the server has no such layer")
	ErrLayerOutOfOrder  = errors.New("an outer layer is still in the way")
	ErrTooManyTools     = errors.New("the gateway's memory has no room for another program")
	ErrNotEnoughCPU     = errors.New("the gateway's processor is too slow for that program")
	ErrNotEnoughRAM     = errors.New("the gateway has too little memory for that program")
	ErrToolNotRunning   = errors.New("that program is not running")
	ErrToolTooWeak      = errors.New("that version of the program does not reach a server this well defended")
)

// running is one program at work on a connection.
type running struct {
	// Software is the program's id, and Version the installed version.
	Software string
	Version  int
	Name     string
	// Layer is what it opens, or empty for a program that does something else.
	Layer Layer
	// work is the processor time it needs, in MHz·seconds, and done is how
	// much of it the gateway has given it.
	work, done float64
	// wipe is set for the LogWiper, which clears lines as it goes.
	wipe *wiping
	// decrypt is the path the Decrypter works on, empty for anything else.
	decrypt string
	// edit is set for the LogEditor: the line it changes, and to what.
	edit *editing
	// keyFrom is set for the loading of a private key: the online time the
	// key was taken at.
	keyFrom int64
	// rooted says this finishing opened the last layer of the way in, which
	// is root; rootFrom, on a server with a key layer, is the online time
	// root's day counts from there.
	rooted   bool
	rootFrom *int64
	// kill is the service this work stops, empty for a program; restarted
	// and downed say how it ended: started again by a watchdog, or the last
	// service, which took the server down.
	kill      string
	restarted bool
	downed    bool
	// social is set for social engineering: a look into somebody, or a try
	// at them for the password, which opens it when it finishes if it was
	// to succeed.
	social *socialWork
}

// editing is the LogEditor's job on a connection: one line of the server's
// log, by its number as the log was shown, and the address it is to say it
// came from.
type editing struct {
	ref    logRef
	number int
	source string
}

// StartEdit sets the LogEditor to work on a line of the log of the server the
// player is connected to. It takes a share of the processor and a place in
// memory like any program and reaches only as far as its version does; like
// the LogWiper it is cleaning up, not an act against the server, so it starts
// no trace.
func (e *Engine) StartEdit(account int64, run *store.Run, sw *world.Software, version int, job editing) (*running, error) {
	v, ok := sw.Version(version)
	if !ok {
		return nil, ErrToolNotInstalled
	}
	g := run.Gateway
	if v.CPUMHz > g.CPUMHz {
		return nil, ErrNotEnoughCPU
	}
	if v.RAMMB > g.RAMMB {
		return nil, ErrNotEnoughRAM
	}
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	if !v.Reaches(conn.Target.Security) {
		e.mu.Unlock()
		return nil, ErrToolTooWeak
	}
	for _, t := range conn.tools {
		if t.Software == sw.ID {
			e.mu.Unlock()
			return nil, ErrToolRunning
		}
	}
	if len(conn.tools) >= maxParallel(g) {
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	tool := &running{
		Software: sw.ID, Version: version, Name: sw.Name,
		work: editLineWork(), edit: &job,
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return &started, nil
}

// editLineWork is the processor time the LogEditor takes over a line, in
// MHz·seconds.
func editLineWork() float64 {
	return EditLine.Seconds() * CPURef
}

// decryptWork is the processor time a file takes to decrypt, in MHz·seconds.
func decryptWork(sizeMB int) float64 {
	return float64(sizeMB) / 1000 * DecryptGB.Seconds() * CPURef
}

// StartDecrypt sets the Decrypter to work on a file of the server the player
// is connected to. It takes a share of the processor and a place in memory
// like any program, reaches only so far as its version does, and asks a lot
// of the gateway.
func (e *Engine) StartDecrypt(account int64, run *store.Run, sw *world.Software, version int, path string, sizeMB int) (*running, error) {
	v, ok := sw.Version(version)
	if !ok {
		return nil, ErrToolNotInstalled
	}
	g := run.Gateway
	if v.CPUMHz > g.CPUMHz {
		return nil, ErrNotEnoughCPU
	}
	if v.RAMMB > g.RAMMB {
		return nil, ErrNotEnoughRAM
	}
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	if !v.Reaches(conn.Target.Security) {
		e.mu.Unlock()
		return nil, ErrToolTooWeak
	}
	for _, t := range conn.tools {
		if t.Software == sw.ID {
			e.mu.Unlock()
			return nil, ErrToolRunning
		}
	}
	if len(conn.tools) >= maxParallel(g) {
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	tool := &running{
		Software: sw.ID, Version: version, Name: sw.Name,
		work: decryptWork(sizeMB), decrypt: path,
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return &started, nil
}

// wiping is the LogWiper's job on a connection: the run's lines on the server,
// the oldest first, a line's worth of processor time each. lines is how many
// it set out to clear, cleared how many it has.
type wiping struct {
	lines, cleared int
}

// wipeLineWork is the processor time one line takes, in MHz·seconds.
func wipeLineWork() float64 {
	return WipeLine.Seconds() * CPURef
}

// StartWipe sets the LogWiper to work on the server the player is connected
// to, to clear the given number of the run's lines there. It takes a share of
// the processor and a place in memory like any program, and starts no trace:
// cleaning up is not an act against the server.
func (e *Engine) StartWipe(account int64, run *store.Run, sw *world.Software, version, lines int) (*running, error) {
	v, ok := sw.Version(version)
	if !ok {
		return nil, ErrToolNotInstalled
	}
	g := run.Gateway
	if v.CPUMHz > g.CPUMHz {
		return nil, ErrNotEnoughCPU
	}
	if v.RAMMB > g.RAMMB {
		return nil, ErrNotEnoughRAM
	}
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	for _, t := range conn.tools {
		if t.Software == sw.ID {
			e.mu.Unlock()
			return nil, ErrToolRunning
		}
	}
	if len(conn.tools) >= maxParallel(g) {
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	tool := &running{
		Software: sw.ID, Version: version, Name: sw.Name,
		work: float64(lines) * wipeLineWork(), wipe: &wiping{lines: lines},
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return &started, nil
}

// ToolTime is how long the program that opens a layer takes: the work the
// layer asks of it against the server — one level of security for each
// level the server has, or for an encrypted login the length of its key —
// divided by the share of the processor it gets. Nothing here has a floor,
// so a faster processor always helps, and nothing else does: the version of
// the program does not enter it.
func ToolTime(layer Layer, security, cpuMHz, parallel int) time.Duration {
	return workTime(layerWork(layer, security), cpuMHz, parallel)
}

// workTime is how long a piece of work takes at the share of the processor it
// gets.
func workTime(work float64, cpuMHz, parallel int) time.Duration {
	if cpuMHz <= 0 || parallel < 1 {
		return 0
	}
	seconds := work / (float64(cpuMHz) / float64(parallel))
	return time.Duration(seconds * float64(time.Second))
}

// toolWork is the processor time a program needs, in MHz·seconds.
func toolWork(security int) float64 {
	return BaseTool.Seconds() * float64(security) * CPURef
}

// maxParallel is how many programs the gateway's memory lets run at once.
func maxParallel(g store.Gateway) int {
	return max(g.RAMMB/RAMPerSlot, 1)
}

// StartTool sets a program to work on the player's connection. It is refused
// unless the layer it opens is the next one in the way, because the order is
// the server's, not the browser's.
func (e *Engine) StartTool(account int64, run *store.Run, sw *world.Software, version int) (*running, error) {
	installed := false
	for _, i := range run.Software {
		if i.Software == sw.ID && i.Version == version {
			installed = true
		}
	}
	if !installed {
		return nil, ErrToolNotInstalled
	}
	v, ok := sw.Version(version)
	if !ok {
		return nil, ErrToolNotInstalled
	}
	g := run.Gateway
	if v.CPUMHz > g.CPUMHz {
		return nil, ErrNotEnoughCPU
	}
	if v.RAMMB > g.RAMMB {
		return nil, ErrNotEnoughRAM
	}
	events := e.env.events()

	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	if !v.Reaches(conn.Target.Security) {
		e.mu.Unlock()
		return nil, ErrToolTooWeak
	}
	if len(conn.tools) >= maxParallel(g) {
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	for _, t := range conn.tools {
		if t.Software == sw.ID {
			e.mu.Unlock()
			return nil, ErrToolRunning
		}
	}
	layer := toolLayer[sw.ID]
	if layer != "" {
		if err := conn.layerReady(layer); err != nil {
			e.mu.Unlock()
			return nil, err
		}
	}
	tool := &running{
		Software: sw.ID, Version: version, Name: sw.Name, Layer: layer,
		work: workOn(events, conn.Target, layerWork(layer, conn.Target.Security)),
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	// Working on the way in is an act against the server, so it is what
	// starts the trace. Masking the monitor is not: it is preparation, and
	// doing it first is what holds the trace to its slower rate.
	if layer != LayerMonitor {
		e.ArmTrace(account, run)
	}
	started := *tool
	return &started, nil
}

// StopTool takes a program off the connection, giving its share of the
// processor back to the others. What it had done is lost.
func (e *Engine) StopTool(account int64, id string) error {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return ErrNoConnection
	}
	conn := r.conn
	found := false
	kept := conn.tools[:0]
	for _, t := range conn.tools {
		if t.Software == id {
			found = true
			continue
		}
		kept = append(kept, t)
	}
	conn.tools = kept
	view := conn.viewWithCPU(conn.cpuMHz)
	e.mu.Unlock()

	if !found {
		return ErrToolNotRunning
	}
	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return nil
}

// layerReady reports whether a layer may be worked on now: it has to be one
// the server has, still closed, and with nothing outside it left to open.
// The caller holds the engine's lock.
func (c *Connection) layerReady(layer Layer) error {
	if !c.has(layer) {
		return ErrLayerAbsent
	}
	if c.open[layer] {
		return ErrLayerOpen
	}
	if layer == LayerMonitor {
		return nil // outside the order: mask it whenever you like
	}
	for _, outer := range entryLayers {
		if outer == layer {
			return nil
		}
		if c.has(outer) && !c.open[outer] {
			return ErrLayerOutOfOrder
		}
	}
	return nil
}

// has reports whether the target has the layer at all. Every server has a
// password; the rest it has or it has not.
func (c *Connection) has(layer Layer) bool {
	return hasLayer(c.Target, layer)
}

// hasLayer reports whether a server has a layer. Every server has a password.
func hasLayer(s *world.Server, layer Layer) bool {
	switch layer {
	case LayerProxy:
		return s.Proxy
	case LayerFirewall:
		return s.Firewall
	case LayerMonitor:
		return s.Monitor
	case LayerPassword:
		return true
	case LayerKey:
		return s.Key != nil
	case LayerEncryption:
		return s.Encryption
	}
	return false
}

// inside reports whether the layers that give root are open: the password,
// and on a server that takes one the key after it. The proxy and the
// firewall only stand in front of the password: shutting them again does not
// take root back. The caller holds the engine's lock.
func (c *Connection) inside() bool {
	return c.open[LayerPassword] && (!c.has(LayerKey) || c.open[LayerKey])
}

// nextLayer names the layer that has to be opened next, or empty once the way
// in is clear.
func (c *Connection) nextLayer() Layer {
	for _, layer := range entryLayers {
		if c.has(layer) && !c.open[layer] {
			return layer
		}
	}
	return ""
}

// closeOneLayer shuts one of the layers the player had opened, which is what
// an administrator does when a trace is well on its way. The password layer
// goes with the others: the run keeps the root it was written down for, but
// on this connection the way in has to be opened again.
//
// Which one it is, is the server's choice, not the player's. The caller holds
// the engine's lock.
func (c *Connection) closeOneLayer() Layer {
	var open []Layer
	for _, layer := range allLayers {
		if c.has(layer) && c.open[layer] {
			open = append(open, layer)
		}
	}
	if len(open) == 0 {
		return ""
	}
	layer := open[rand.IntN(len(open))]
	c.open[layer] = false
	c.Root = c.inside()
	// A program working on that layer has lost its ground.
	kept := c.tools[:0]
	for _, tool := range c.tools {
		if tool.Layer == layer {
			continue
		}
		kept = append(kept, tool)
	}
	c.tools = kept
	return layer
}

// advanceTools gives every running program its share of the processor for dt
// and reports what finished, and the lines a LogWiper cleared on the way: one
// entry of cleared for each line, the oldest first. The caller holds the
// engine's lock.
func (c *Connection) advanceTools(dt time.Duration, cpuMHz int) (done, cleared []*running) {
	if len(c.tools) == 0 || c.State != StateConnected {
		return nil, nil
	}
	share := float64(cpuMHz) / float64(len(c.tools)) * dt.Seconds()
	kept := make([]*running, 0, len(c.tools))
	for _, t := range c.tools {
		t.done += share
		if w := t.wipe; w != nil {
			due := min(int(t.done/wipeLineWork()), w.lines)
			if t.done >= t.work {
				due = w.lines
			}
			for ; w.cleared < due; w.cleared++ {
				cleared = append(cleared, t)
			}
		}
		if t.done < t.work {
			kept = append(kept, t)
			continue
		}
		layer := t.Layer
		if s := t.social; s != nil && s.success {
			layer = LayerPassword
		}
		if layer != "" {
			if c.open == nil {
				c.open = map[Layer]bool{}
			}
			c.open[layer] = true
			if layer == LayerKey {
				c.keyFrom = t.keyFrom
			}
			// The layer that completes the way in is what wins root. On a
			// server with a key layer root lasts as long as the key: its day
			// counts from when the key was taken.
			if !c.Root && c.inside() {
				c.Root, t.rooted = true, true
				if c.Target.Key != nil {
					from := c.keyFrom
					t.rootFrom = &from
				}
			}
		}
		done = append(done, t)
	}
	c.tools = kept
	return done, cleared
}

// toolViews describes the running programs to the browser.
func (c *Connection) toolViews(cpuMHz int) []ToolView {
	out := make([]ToolView, 0, len(c.tools))
	for _, t := range c.tools {
		progress := 0.0
		if t.work > 0 {
			progress = math.Min(t.done/t.work, 1)
		}
		left := time.Duration(0)
		if cpuMHz > 0 && len(c.tools) > 0 {
			seconds := (t.work - t.done) / (float64(cpuMHz) / float64(len(c.tools)))
			left = time.Duration(max(seconds, 0) * float64(time.Second))
		}
		out = append(out, ToolView{
			ID: t.Software, Name: t.Name, Version: t.Version,
			Progress: math.Round(progress*1000) / 1000,
			Left:     left.Round(100 * time.Millisecond).Seconds(),
		})
	}
	return out
}

// layerViews describes the target's defences and what is open.
func (c *Connection) layerViews() []LayerView {
	var out []LayerView
	for _, layer := range allLayers {
		if !c.has(layer) {
			continue
		}
		v := LayerView{Name: string(layer), Open: c.open[layer]}
		if layer == LayerKey {
			v.Key = &KeyLayerView{Admin: c.Target.Key.Admin, Path: c.Target.Key.Path}
		}
		if layer == LayerEncryption && c.cipher != nil && !c.open[layer] {
			v.Cipher = &CipherView{Text: c.cipher.text, Left: CipherWrongs - c.cipher.wrong}
		}
		out = append(out, v)
	}
	return out
}
