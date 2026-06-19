package http

import (
	"net/http"

	"github.com/gorilla/mux"
	infraws "plc-bridge/server/infrastructure/ws"
)

func NewRouter(h *Handlers, hub *infraws.Hub, ui http.Handler) http.Handler {
	r := mux.NewRouter()

	// WebSocket
	r.HandleFunc("/ws", infraws.ServeWS(hub))

	// API
	api := r.PathPrefix("/api").Subrouter()
	api.Use(corsMiddleware)

	api.HandleFunc("/agents", h.GetAgents).Methods(http.MethodGet)

	api.HandleFunc("/adapters", h.GetAdapters).Methods(http.MethodGet)
	api.HandleFunc("/adapters", h.CreateAdapter).Methods(http.MethodPost)
	api.HandleFunc("/adapters/{id}", h.UpdateAdapter).Methods(http.MethodPut)
	api.HandleFunc("/adapters/{id}", h.DeleteAdapter).Methods(http.MethodDelete)
	api.HandleFunc("/adapters/{id}/values", h.GetLatestValues).Methods(http.MethodGet)
	api.HandleFunc("/adapters/{id}/status", h.AdapterStatus).Methods(http.MethodGet)
	api.HandleFunc("/adapters/{id}/test", h.TestConnection).Methods(http.MethodPost)

	api.HandleFunc("/tags", h.GetTags).Methods(http.MethodGet)
	api.HandleFunc("/tags", h.CreateTag).Methods(http.MethodPost)
	api.HandleFunc("/tags/{id}", h.DeleteTag).Methods(http.MethodDelete)
	api.HandleFunc("/tags/{id}/values", h.GetTagValues).Methods(http.MethodGet)

	api.HandleFunc("/tunnels", h.GetTunnels).Methods(http.MethodGet)
	api.HandleFunc("/tunnels", h.CreateTunnel).Methods(http.MethodPost)
	api.HandleFunc("/tunnels/{id}", h.StopTunnel).Methods(http.MethodDelete)

	api.HandleFunc("/comcom/status", h.ComcomStatus).Methods(http.MethodGet)
	api.HandleFunc("/comcom/pairs", h.ListComPairs).Methods(http.MethodGet)
	api.HandleFunc("/comcom/pairs", h.CreateComPair).Methods(http.MethodPost)
	api.HandleFunc("/comcom/pairs/{index}", h.DeleteComPair).Methods(http.MethodDelete)

	// SPA fallback
	r.PathPrefix("/").Handler(ui)

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
