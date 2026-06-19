package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"plc-bridge/relay/hub"
	"plc-bridge/relay/pkg/config"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	h := hub.New()
	go h.Run()

	r := mux.NewRouter()
	r.HandleFunc("/ws", h.ServeAgent)
	r.HandleFunc("/bridge", h.ServeBridge)
	r.HandleFunc("/health", healthHandler).Methods(http.MethodGet)
	r.Use(accessLogMiddleware)

	addr := ":" + cfg.Port
	rawLn, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("relay: cannot bind to %s: %v\n  → port may already be in use or blocked by firewall", addr, err)
	}
	ln := noDelayListener{rawLn}
	log.Printf("════════════════════════════════════════")
	log.Printf("  PLC Bridge Relay started")
	log.Printf("  Listening on 0.0.0.0:%s (TCP)", cfg.Port)
	log.Printf("  agents  → ws://<this-ip>:%s/ws", cfg.Port)
	log.Printf("  server  → ws://<this-ip>:%s/bridge", cfg.Port)
	log.Printf("  health  → http://<this-ip>:%s/health", cfg.Port)
	log.Printf("════════════════════════════════════════")

	srv := &http.Server{Handler: r, ReadTimeout: 30 * time.Second}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("relay serve: %v", err)
		}
	}()

	<-quit
	log.Println("relay: shutting down")
}

// noDelayListener устанавливает TCP_NODELAY на каждом входящем соединении.
// Без этого алгоритм Nagle задерживает мелкие USB/IP пакеты до 200 мс каждый.
type noDelayListener struct{ net.Listener }

func (l noDelayListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return conn, nil
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "plc-bridge-relay"})
}

func accessLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[http] %s %s  from %s", r.Method, r.URL.Path, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}
