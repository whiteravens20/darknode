// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"strings"
)

// The encrypted login. On the best-defended servers the way in starts with
// an encrypted login, before every other layer, and the trace runs from the
// moment of connecting. Decipher breaks it in time, the longer the key the
// longer; or a player who works out the cipher types the plaintext: the
// words of the login, shifted along the alphabet by a number the run keeps
// for the server, new words on every connection. Three wrong answers and the
// server cuts the connection.

// keyBits is how long the key of a server's encrypted login is: the
// stronger the server, the longer.
func keyBits(security int) int {
	switch {
	case security >= 10:
		return 256
	case security == 9:
		return 192
	}
	return 128
}

// cipherWork is the processor time Decipher needs against a server, in
// MHz·seconds: CipherBase for the shortest key, doubling with every 64 bits
// more.
func cipherWork(security int) float64 {
	return CipherBase.Seconds() * math.Pow(2, float64(keyBits(security)-128)/64) * CPURef
}

// layerWork is the processor time the program that opens a layer needs
// against a server.
func layerWork(layer Layer, security int) float64 {
	if layer == LayerEncryption {
		return cipherWork(security)
	}
	return toolWork(security)
}

// cipherLogin is an encrypted login as a connection meets it: the words and
// what they read as, and how many wrong answers the server has taken.
type cipherLogin struct {
	plain, text string
	wrong       int
}

// cipherWords are the words a login is made of.
var cipherWords = []string{
	"ANCHOR", "BEACON", "BRIDGE", "CANDLE", "CASTLE", "COPPER", "DESERT", "EMBER",
	"FALCON", "FOREST", "GARDEN", "GLACIER", "HARBOUR", "HOLLOW", "ISLAND", "LANTERN",
	"LEDGER", "MARBLE", "NORTH", "ORCHARD", "PILOT", "RIVER", "SIGNAL", "SILVER",
	"SUMMIT", "TIMBER", "VELVET", "WILLOW", "WINTER", "ZENITH",
}

// newCipher is the login a connection to a server meets: three words drawn
// for this connection, shifted by the run's number for the server.
func newCipher(runID int64, server string, dice *rand.Rand) *cipherLogin {
	words := make([]string, 3)
	for i := range words {
		words[i] = cipherWords[dice.IntN(len(cipherWords))]
	}
	plain := strings.Join(words, " ")
	return &cipherLogin{plain: plain, text: rotate(plain, cipherShift(runID, server))}
}

// cipherShift is how far along the alphabet a server's login shifts its
// letters for a run: from 1 to 25, the same for the whole run.
func cipherShift(runID int64, server string) int {
	h := fnv.New32a()
	fmt.Fprintf(h, "%d/%s", runID, server)
	return 1 + int(h.Sum32()%25)
}

// rotate shifts every capital letter of s along the alphabet by n.
func rotate(s string, n int) string {
	return strings.Map(func(r rune) rune {
		if r < 'A' || r > 'Z' {
			return r
		}
		return 'A' + (r-'A'+rune(n))%26
	}, s)
}

// plaintext is an answer as it is compared: capitals, one space between
// words.
func plaintext(s string) string {
	return strings.Join(strings.Fields(strings.ToUpper(s)), " ")
}

// What an answer at an encrypted login did.
type cipherOutcome int

const (
	cipherOpened cipherOutcome = iota
	cipherWrong
	cipherCut
)

// Cipher is the encrypted login of the player's connection, and how many
// wrong answers the server still takes.
func (e *Engine) Cipher(account int64) (string, int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		return "", 0, ErrNoConnection
	}
	c := r.conn
	if c.cipher == nil {
		return "", 0, ErrLayerAbsent
	}
	if c.open[LayerEncryption] {
		return "", 0, ErrLayerOpen
	}
	return c.cipher.text, CipherWrongs - c.cipher.wrong, nil
}

// AnswerCipher checks a plaintext against the encrypted login of the
// player's connection. Right, it opens the layer at once, and Decipher has
// nothing left to do there; wrong, it counts, and after the last wrong
// answer the server will have the player no longer: the caller leaves as
// `disconnect` does. It reports how many wrong answers are left.
func (e *Engine) AnswerCipher(account int64, answer string) (cipherOutcome, int, error) {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return 0, 0, ErrNoConnection
	}
	c := r.conn
	switch {
	case c.cipher == nil:
		e.mu.Unlock()
		return 0, 0, ErrLayerAbsent
	case c.open[LayerEncryption]:
		e.mu.Unlock()
		return 0, 0, ErrLayerOpen
	}
	if plaintext(answer) != c.cipher.plain {
		c.cipher.wrong++
		left := CipherWrongs - c.cipher.wrong
		view := c.viewWithCPU(c.cpuMHz)
		e.mu.Unlock()
		if left <= 0 {
			return cipherCut, 0, nil
		}
		e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
		return cipherWrong, left, nil
	}
	c.open[LayerEncryption] = true
	kept := c.tools[:0]
	for _, t := range c.tools {
		if t.Layer != LayerEncryption {
			kept = append(kept, t)
		}
	}
	c.tools = kept
	view := c.viewWithCPU(c.cpuMHz)
	e.mu.Unlock()
	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return cipherOpened, CipherWrongs - c.cipher.wrong, nil
}

func (e *Env) cipherCmd(ctx context.Context, c cmd) (Result, error) {
	target := c.conn.Target
	if !target.Encryption {
		return errorResult(fmt.Sprintf("%s has no encrypted login.", target.Name)), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	refused := func(err error) (Result, bool, error) {
		switch {
		case errors.Is(err, ErrLayerOpen):
			return errorResult("The encryption is open already."), true, nil
		case errors.Is(err, ErrNoConnection):
			return errorResult("You are not connected to anything. Type `connect <ip>`."), true, nil
		case err != nil:
			return Result{}, true, err
		}
		return Result{}, false, nil
	}
	if len(c.args) == 0 {
		text, left, err := live.Cipher(c.p.AccountID)
		if out, done, err := refused(err); done {
			return out, err
		}
		return Result{Lines: []Line{
			{Text: fmt.Sprintf("The login of %s is encrypted: %s", target.Name, text), Kind: KindOK},
			{Text: "  Every letter is shifted along the alphabet by the same number. `cipher <plaintext>` opens it, or `run decipher`.", Kind: KindDim},
			{Text: fmt.Sprintf("  %d wrong answer(s) and %s cuts you off.", left, target.Name), Kind: KindDim},
		}}, nil
	}
	outcome, left, err := live.AnswerCipher(c.p.AccountID, strings.Join(c.args, " "))
	if out, done, err := refused(err); done {
		return out, err
	}
	switch outcome {
	case cipherWrong:
		return errorResult(fmt.Sprintf("That is not it. %d more wrong answer(s) and %s cuts you off.", left, target.Name)), nil
	case cipherCut:
		return e.leave(ctx, c, fmt.Sprintf("%d wrong answers: %s closed the connection.", CipherWrongs, target.Name))
	}
	return Result{Lines: []Line{
		{Text: fmt.Sprintf("The encryption of %s is open.", target.Name), Kind: KindOK},
	}}, nil
}
