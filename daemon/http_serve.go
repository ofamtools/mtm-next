package daemon

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"ofam.dev/mtm-next/mdweb"
	"ofam.dev/mtm-next/panehost"
)

// webRoutes mounts the web viewer and file server: /md/... and its alias
// /files/..., which redirects to /md/files/... so both spellings work.
func webRoutes(mux *http.ServeMux, md http.Handler) {
	mux.Handle("/md", http.RedirectHandler("/md/", http.StatusMovedPermanently))
	mux.Handle("/md/", md)
	alias := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := (&url.URL{Path: "/md" + r.URL.Path, RawQuery: r.URL.RawQuery}).String()
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	})
	mux.Handle("/files", alias)
	mux.Handle("/files/", alias)
}

// startHTTP starts the shared HTTP server when a Store is configured and MCP
// is not disabled: /mcp for this host only, the web routes for this host and,
// on a second listener, for Tailscale peers.
func (s *Server) startHTTP(handoff *daemonHandoff, unixLn net.Listener) error {
	if s.cfg.Store == nil || s.cfg.DisableMCP {
		if handoff != nil && handoff.MCPFD >= 0 {
			_ = os.NewFile(uintptr(handoff.MCPFD), "unused-mcp-listener").Close()
		}
		return nil
	}
	var httpLn net.Listener
	var err error
	if handoff != nil && handoff.MCPFD >= 0 {
		httpLn, err = adoptFileListener(handoff.MCPFD, "mcp-listener")
	} else {
		httpLn, err = listenMCP(s.cfg.MCPAddr)
	}
	if err != nil {
		_ = unixLn.Close()
		if handoff == nil {
			_ = os.Remove(s.socketPath)
		}
		return fmt.Errorf("daemon: listen mcp http %q: %w", s.cfg.MCPAddr, err)
	}
	webIndexPath := s.cfg.WebIndexPath
	if webIndexPath == "" && s.socketPath != "" {
		webIndexPath = filepath.Join(filepath.Dir(s.socketPath), "mdweb-index.json")
	}
	webConfig := mdweb.Config{
		BasePath:               "/md",
		AllowAnyLocalFile:      true,
		IndexPath:              webIndexPath,
		DisableSideBySide:      s.cfg.DisableWebSideBySide,
		DisableSideBySideProxy: s.cfg.DisableWebSideBySideProxy,
	}
	if !s.cfg.DisableWebIndexAutoRefresh {
		webConfig.IndexRefreshInterval = mdweb.DefaultIndexRefreshInterval
	}
	mdHandler := mdweb.NewHandler(webConfig)
	// The primary listener: everything that is not a web route is MCP, and
	// MCP answers this host only, whatever address the listener is bound to.
	mux := http.NewServeMux()
	webRoutes(mux, mdHandler)
	var mcpHandler http.Handler
	if s.cfg.NewMCPHandler != nil {
		mcpHandler = s.cfg.NewMCPHandler(s.mcpHostDeps())
	} else {
		mcpHandler = defaultHealthHandler()
	}
	mux.Handle("/", LoopbackOnlyMiddleware(mcpHandler))
	httpSrv := &http.Server{Handler: TailscaleAccessMiddleware(mux)}

	tsLn, tsSrv := s.listenTailscaleWeb(httpLn, mdHandler)

	s.mu.Lock()
	s.httpLn = httpLn
	s.httpSrv = httpSrv
	s.mdWeb = mdHandler
	s.mcpURL = "http://" + httpLn.Addr().String()
	if tsLn != nil {
		s.tsSrv = tsSrv
		s.tailscaleURL = "http://" + tsLn.Addr().String()
	}
	s.mu.Unlock()

	serve := func(srv *http.Server, ln net.Listener) {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			_ = srv.Serve(ln)
		}()
	}
	serve(httpSrv, httpLn)
	if tsLn != nil {
		serve(tsSrv, tsLn)
	}
	return nil
}

// listenTailscaleWeb binds the web-only listener on the host's Tailscale
// address when Config.TailscaleAccess is on and the host has one. It carries
// no /mcp route. A failure to bind leaves the daemon on loopback only.
func (s *Server) listenTailscaleWeb(primary net.Listener, md http.Handler) (net.Listener, *http.Server) {
	if !s.cfg.TailscaleAccess {
		return nil, nil
	}
	detect := s.cfg.DetectTailscaleIP
	if detect == nil {
		detect = DetectTailscaleIP
	}
	ip := detect()
	if ip == nil {
		return nil, nil
	}
	port := 0
	if tcp, ok := primary.Addr().(*net.TCPAddr); ok {
		port = tcp.Port
	}
	ln, err := listenTailscale(ip, port)
	if err != nil {
		return nil, nil
	}
	mux := http.NewServeMux()
	webRoutes(mux, md)
	return ln, &http.Server{Handler: TailscaleAccessMiddleware(mux)}
}

// TailscaleURL returns the base URL of the web routes on the host's Tailscale
// address (e.g. "http://100.64.0.5:4388"), or "" when that listener is off.
func (s *Server) TailscaleURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tailscaleURL
}

func (s *Server) mcpHostDeps() panehost.MCPHostDeps {
	cfgDir := s.cfg.ConfigDir
	if cfgDir == "" {
		cfgDir = DefaultConfigDir()
	}
	return panehost.MCPHostDeps{
		Store:              s.cfg.Store,
		ConfigAccess:       s.cfg.ConfigAccess,
		ConfigDir:          cfgDir,
		RefreshSchemas:     s.cfg.RefreshSchemas,
		ActiveTurn:         s.ActiveTurn,
		PaneSearchLiveData: s.paneSearchLiveData,
		Runtime:            NewServerPaneRuntime(s),
		Handoffs:           s.handoffs,
		ResolveLaunch: func(harnessID, mcpURL, paneID, customCmd string) (string, map[string]string, error) {
			return ResolveHarnessLaunch(cfgDir, harnessID, mcpURL, paneID, customCmd)
		},
		ResolveLaunchWithPrompt: func(harnessID, mcpURL, paneID, customCmd, prompt string) (panehost.PaneLaunchSpec, error) {
			cmd, env, delivered, err := ResolveHarnessLaunchWithPrompt(cfgDir, harnessID, mcpURL, paneID, customCmd, prompt)
			return panehost.PaneLaunchSpec{Cmd: cmd, Env: env, PromptDeliveredInCmd: delivered}, err
		},
		ResolveLaunchWithModel: func(harnessID, model, mcpURL, paneID, customCmd, prompt string) (panehost.PaneLaunchSpec, error) {
			cmd, env, delivered, err := ResolveHarnessLaunchWithModel(s.cfg.Store, cfgDir, harnessID, model, mcpURL, paneID, customCmd, prompt)
			return panehost.PaneLaunchSpec{Cmd: cmd, Env: env, PromptDeliveredInCmd: delivered}, err
		},
		Deliver: PromptDelivery(cfgDir),
		MCPURL: func(paneID string) string {
			if base := s.MCPURL(); base != "" {
				return base + "/mcp/" + url.PathEscape(paneID)
			}
			return ""
		},
	}
}

func defaultHealthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
		}
	})
}
