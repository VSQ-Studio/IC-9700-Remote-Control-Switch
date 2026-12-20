package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
)

// PreampWindowService runs the preamp panel in a separate native window,
// following the same single-window helper-process design as the SAT panel.
// The main process remains the sole owner of the radio connection and CI-V IO.
type PreampWindowService struct {
	mu      sync.Mutex
	server  *http.Server
	process *exec.Cmd
	token   string
	uiScale int
}

type preampRPCRequest struct {
	Control string `json:"control"`
	Band    string `json:"band"`
	Value   int    `json:"value"`
	Enabled bool   `json:"enabled"`
}

type preampRPCResponse struct {
	OK    bool               `json:"ok"`
	Error string             `json:"error,omitempty"`
	State *PreampWindowState `json:"state,omitempty"`
	Scale int                `json:"scale,omitempty"`
}

func NewPreampWindowService() *PreampWindowService {
	return &PreampWindowService{uiScale: 100}
}

func (s *PreampWindowService) Start(owner *App, theme string, scale int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.uiScale = normalizeUIScale(scale)
	if s.process != nil {
		if s.process.ProcessState == nil {
			focusPreampWindow()
			return nil
		}
		s.process = nil
	}
	if s.server != nil {
		_ = s.server.Close()
		s.server = nil
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("start preamp IPC listener: %w", err)
	}

	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		_ = listener.Close()
		return fmt.Errorf("generate preamp IPC token: %w", err)
	}
	s.token = hex.EncodeToString(tokenBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/preamp/state", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writePreampRPC(w, http.StatusMethodNotAllowed, preampRPCResponse{OK: false, Error: "method not allowed"})
			return
		}
		state := owner.GetPreampWindowState()
		writePreampRPC(w, http.StatusOK, preampRPCResponse{OK: true, State: &state})
	}))
	mux.HandleFunc("/api/preamp/ui-scale", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writePreampRPC(w, http.StatusMethodNotAllowed, preampRPCResponse{OK: false, Error: "method not allowed"})
			return
		}
		s.mu.Lock()
		scale := normalizeUIScale(s.uiScale)
		s.mu.Unlock()
		writePreampRPC(w, http.StatusOK, preampRPCResponse{OK: true, Scale: scale})
	}))
	mux.HandleFunc("/api/preamp/control", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		var req preampRPCRequest
		if !decodeRPC(r, &req) {
			writePreampRPC(w, http.StatusBadRequest, preampRPCResponse{OK: false, Error: "invalid request"})
			return
		}
		if err := owner.SetPreampWindowControl(req.Control, req.Band, req.Value, req.Enabled); err != nil {
			writePreampRPC(w, http.StatusBadRequest, preampRPCResponse{OK: false, Error: err.Error()})
			return
		}
		state := owner.GetPreampWindowState()
		writePreampRPC(w, http.StatusOK, preampRPCResponse{OK: true, State: &state})
	}))

	s.server = &http.Server{Handler: mux}
	go func(server *http.Server, l net.Listener) {
		if err := server.Serve(l); err != nil && err != http.ErrServerClosed {
			// Main process owns the helper lifetime; the child window is user-facing.
		}
	}(s.server, listener)

	exe, err := os.Executable()
	if err != nil {
		_ = s.server.Close()
		_ = listener.Close()
		return fmt.Errorf("locate application executable: %w", err)
	}
	args := []string{
		"--preamp",
		"--rpc-port", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port),
		"--rpc-token", s.token,
		"--theme", sanitizeTheme(theme),
		"--ui-scale", strconv.Itoa(normalizeUIScale(scale)),
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = executableDir(exe)
	if err := cmd.Start(); err != nil {
		_ = s.server.Close()
		_ = listener.Close()
		return fmt.Errorf("start preamp window: %w", err)
	}
	s.process = cmd
	go func(started *exec.Cmd) {
		_ = started.Wait()
		s.mu.Lock()
		if s.process == started {
			s.process = nil
		}
		s.mu.Unlock()
	}(cmd)
	return nil
}

func (s *PreampWindowService) SetUIScale(scale int) {
	s.mu.Lock()
	s.uiScale = normalizeUIScale(scale)
	s.mu.Unlock()
}

func (s *PreampWindowService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		_ = s.server.Close()
		s.server = nil
	}
	if s.process != nil && s.process.Process != nil {
		_ = s.process.Process.Kill()
		s.process = nil
	}
}

func (s *PreampWindowService) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-IC9700-PREAMP-TOKEN")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("X-IC9700-PREAMP-TOKEN") != s.token {
			writePreampRPC(w, http.StatusUnauthorized, preampRPCResponse{OK: false, Error: "unauthorized"})
			return
		}
		next(w, r)
	}
}

func writePreampRPC(w http.ResponseWriter, status int, payload preampRPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
