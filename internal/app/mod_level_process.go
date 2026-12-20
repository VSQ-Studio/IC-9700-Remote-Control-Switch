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

// ModLevelWindowService hosts a native helper window while keeping the main
// process as the sole owner of the radio connection and CI-V transaction lock.
type ModLevelWindowService struct {
	mu      sync.Mutex
	server  *http.Server
	process *exec.Cmd
	token   string
	uiScale int
}

type modLevelRPCRequest struct {
	Input string `json:"input"`
	Level int    `json:"level"`
}

type modLevelRPCResponse struct {
	OK    bool                 `json:"ok"`
	Error string               `json:"error,omitempty"`
	State *ModLevelWindowState `json:"state,omitempty"`
	Scale int                  `json:"scale,omitempty"`
}

func NewModLevelWindowService() *ModLevelWindowService {
	return &ModLevelWindowService{uiScale: 100}
}

func (s *ModLevelWindowService) Start(owner *App, theme string, scale int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.uiScale = normalizeUIScale(scale)
	if s.process != nil {
		if s.process.ProcessState == nil {
			focusModLevelWindow()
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
		return fmt.Errorf("start MOD Level IPC listener: %w", err)
	}
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		_ = listener.Close()
		return fmt.Errorf("generate MOD Level IPC token: %w", err)
	}
	s.token = hex.EncodeToString(tokenBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/mod-level/state", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeModLevelRPC(w, http.StatusMethodNotAllowed, modLevelRPCResponse{OK: false, Error: "method not allowed"})
			return
		}
		state := owner.GetModLevelWindowState()
		writeModLevelRPC(w, http.StatusOK, modLevelRPCResponse{OK: true, State: &state})
	}))
	mux.HandleFunc("/api/mod-level/ui-scale", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeModLevelRPC(w, http.StatusMethodNotAllowed, modLevelRPCResponse{OK: false, Error: "method not allowed"})
			return
		}
		s.mu.Lock()
		currentScale := normalizeUIScale(s.uiScale)
		s.mu.Unlock()
		writeModLevelRPC(w, http.StatusOK, modLevelRPCResponse{OK: true, Scale: currentScale})
	}))
	mux.HandleFunc("/api/mod-level/value", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		var request modLevelRPCRequest
		if !decodeRPC(r, &request) {
			writeModLevelRPC(w, http.StatusBadRequest, modLevelRPCResponse{OK: false, Error: "invalid request"})
			return
		}
		if err := owner.SetModLevelWindowValue(request.Input, request.Level); err != nil {
			writeModLevelRPC(w, http.StatusBadRequest, modLevelRPCResponse{OK: false, Error: err.Error()})
			return
		}
		state := owner.GetModLevelWindowState()
		writeModLevelRPC(w, http.StatusOK, modLevelRPCResponse{OK: true, State: &state})
	}))

	s.server = &http.Server{Handler: mux}
	go func(server *http.Server, l net.Listener) {
		if err := server.Serve(l); err != nil && err != http.ErrServerClosed {
			// Main process owns the helper lifetime.
		}
	}(s.server, listener)

	exe, err := os.Executable()
	if err != nil {
		_ = s.server.Close()
		_ = listener.Close()
		return fmt.Errorf("locate application executable: %w", err)
	}
	args := []string{
		"--mod-level",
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
		return fmt.Errorf("start MOD Level window: %w", err)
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

func (s *ModLevelWindowService) SetUIScale(scale int) {
	s.mu.Lock()
	s.uiScale = normalizeUIScale(scale)
	s.mu.Unlock()
}

func (s *ModLevelWindowService) Stop() {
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

func (s *ModLevelWindowService) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-IC9700-MODLEVEL-TOKEN")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("X-IC9700-MODLEVEL-TOKEN") != s.token {
			writeModLevelRPC(w, http.StatusUnauthorized, modLevelRPCResponse{OK: false, Error: "unauthorized"})
			return
		}
		next(w, r)
	}
}

func writeModLevelRPC(w http.ResponseWriter, status int, payload modLevelRPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
