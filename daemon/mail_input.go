package daemon

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/ptyhost"
)

func (s *Server) wakeSettings() config.MailWakeSettings {
	out := config.LoadMailWakeSettings(s.cfg.ConfigDir)
	if s.cfg.WakeQuietWindow != nil {
		out.QuietWindow = *s.cfg.WakeQuietWindow
	}
	if s.cfg.WakeHoldInLiveMode != nil {
		out.HoldInLiveMode = *s.cfg.WakeHoldInLiveMode
	}
	if s.cfg.WakeGuardUnsubmitted != nil {
		out.GuardUnsubmitted = *s.cfg.WakeGuardUnsubmitted
	}
	return out
}

// inputGuard looks up per-pane locks and serializes updates to client claims.
// Keyboard writes on separate panes are independent.
type inputGuard struct {
	mu    sync.Mutex
	panes map[string]*paneInput

	liveMu  sync.Mutex
	clients map[string]string
}

type paneInput struct {
	// Held across a keyboard write or a complete wake, including its Enter.
	mu sync.Mutex

	lastHumanWrite time.Time
	line           ptyhost.InputLine
	liveClients    map[string]bool
	liveEnteredAt  time.Time
	released       bool // the last client left live mode with a wake already held
}

func (g *inputGuard) pane(id string) *paneInput {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.panes == nil {
		g.panes = make(map[string]*paneInput)
	}
	if g.panes[id] == nil {
		g.panes[id] = &paneInput{}
	}
	return g.panes[id]
}

func (g *inputGuard) forget(id string) {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	g.mu.Lock()
	delete(g.panes, id)
	g.mu.Unlock()
	for client, pane := range g.clients {
		if pane == id {
			delete(g.clients, client)
		}
	}
}

func (s *Server) writeHumanInput(pane string, raw []byte) error {
	if _, _, found := s.host.ExitStatus(pane); !found {
		return s.host.Write(pane, raw)
	}
	input := s.input.pane(pane)
	input.mu.Lock()
	defer input.mu.Unlock()
	if err := s.host.Write(pane, raw); err != nil {
		return err
	}
	if input.line.Record(raw) {
		input.lastHumanWrite = s.clock()
		input.released = false
		s.flushWakeLocked(pane, input)
	}
	return nil
}

func (s *Server) handleLiveInputRequest(req Request) Response {
	if strings.TrimSpace(req.ClientID) == "" {
		return Response{Error: fmt.Sprintf("%s: clientId is required", OpSetLiveInput)}
	}
	if prev := s.setLiveInput(req.ClientID, req.PaneID); prev != "" {
		s.flushWake(prev)
	}
	return Response{OK: true}
}

func (s *Server) setLiveInput(client, pane string) string {
	g := &s.input
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	if pane != "" {
		if exited, _, found := s.host.ExitStatus(pane); !found || exited {
			pane = ""
		}
	}
	prev := g.clients[client]
	if prev == pane {
		return ""
	}
	// Register the new target before waking the old pane. After the RPC
	// succeeds the client can safely send its first key to the new target.
	if pane != "" {
		input := g.pane(pane)
		input.mu.Lock()
		if len(input.liveClients) == 0 {
			input.liveClients = make(map[string]bool)
			input.liveEnteredAt = s.clock()
			input.released = false
		}
		input.liveClients[client] = true
		input.mu.Unlock()
		if g.clients == nil {
			g.clients = make(map[string]string)
		}
		g.clients[client] = pane
	} else {
		delete(g.clients, client)
	}
	if prev != "" {
		input := g.pane(prev)
		input.mu.Lock()
		delete(input.liveClients, client)
		if len(input.liveClients) == 0 {
			input.liveEnteredAt = time.Time{}
			input.released = !input.line.Unsubmitted() && s.wakes.held(prev) > 0
		}
		input.mu.Unlock()
	}
	return prev
}
