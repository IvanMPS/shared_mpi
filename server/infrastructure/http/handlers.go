package http

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"plc-bridge/server/app/command"
	"plc-bridge/server/app/query"
	"plc-bridge/server/domain"
	"plc-bridge/server/infrastructure/comcom"
	infraws "plc-bridge/server/infrastructure/ws"
)

type Handlers struct {
	hub             *infraws.Hub
	comcomMgr       *comcom.Manager
	adapterRepo     domain.AdapterRepository
	createAdapter   *command.CreateAdapterHandler
	deleteAdapter   *command.DeleteAdapterHandler
	updateAdapter   *command.UpdateAdapterHandler
	createTag       *command.CreateTagHandler
	deleteTag       *command.DeleteTagHandler
	getAdapters     *query.GetAdaptersHandler
	getTags         *query.GetTagsHandler
	getTagValues    *query.GetTagValuesHandler
	getLatestValues *query.GetLatestValuesHandler
	startTunnel     func(adapterID, virtualPort, internalPort string) (*domain.Tunnel, error)
	stopTunnel      func(tunnelID string) error
	listTunnels     func() ([]*domain.Tunnel, error)
	startUSBTunnel     func(adapterID, agentID string) (*domain.Tunnel, error)
	usbStatus          func(adapterID string) *AdapterStatusResult
	onAdapterChanged   func(adapterID string)
}

func NewHandlers(
	hub *infraws.Hub,
	mgr *comcom.Manager,
	adapterRepo domain.AdapterRepository,
	createAdapter *command.CreateAdapterHandler,
	deleteAdapter *command.DeleteAdapterHandler,
	updateAdapter *command.UpdateAdapterHandler,
	createTag *command.CreateTagHandler,
	deleteTag *command.DeleteTagHandler,
	getAdapters *query.GetAdaptersHandler,
	getTags *query.GetTagsHandler,
	getTagValues *query.GetTagValuesHandler,
	getLatest *query.GetLatestValuesHandler,
	startTunnel func(string, string, string) (*domain.Tunnel, error),
	stopTunnel func(string) error,
	listTunnels func() ([]*domain.Tunnel, error),
	startUSBTunnel func(adapterID, agentID string) (*domain.Tunnel, error),
	usbStatus func(adapterID string) *AdapterStatusResult,
) *Handlers {
	return &Handlers{
		hub: hub, comcomMgr: mgr, adapterRepo: adapterRepo,
		createAdapter: createAdapter, deleteAdapter: deleteAdapter, updateAdapter: updateAdapter,
		createTag: createTag, deleteTag: deleteTag,
		getAdapters: getAdapters, getTags: getTags,
		getTagValues: getTagValues, getLatestValues: getLatest,
		startTunnel: startTunnel, stopTunnel: stopTunnel, listTunnels: listTunnels,
		startUSBTunnel: startUSBTunnel,
		usbStatus:      usbStatus,
	}
}

// SetOnAdapterChanged registers a callback invoked after adapter/tag creates, updates or deletes.
// The poller calls RefreshAdapter in response to keep polling up-to-date.
func (h *Handlers) SetOnAdapterChanged(fn func(adapterID string)) {
	h.onAdapterChanged = fn
}

func (h *Handlers) notifyChanged(adapterID string) {
	if h.onAdapterChanged != nil && adapterID != "" {
		go h.onAdapterChanged(adapterID)
	}
}

// AdapterStatusResult is the response body for GET /api/adapters/:id/status.
type AdapterStatusResult struct {
	AgentConnected bool   `json:"agent_connected"`
	TunnelActive   bool   `json:"tunnel_active"`
	VhciConnected  bool   `json:"vhci_connected"`
	BytesIn        int64  `json:"bytes_in"`
	BytesOut       int64  `json:"bytes_out"`
	ConnectedSec   int64  `json:"connected_sec,omitempty"`
	LastActiveSec  int64  `json:"last_active_sec,omitempty"`
	Note           string `json:"note,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (h *Handlers) GetAgents(w http.ResponseWriter, r *http.Request) {
	agents := h.hub.Agents()
	type agentInfo struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	list := make([]agentInfo, 0, len(agents))
	for id, name := range agents {
		list = append(list, agentInfo{ID: id, Name: name})
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handlers) GetAdapters(w http.ResponseWriter, r *http.Request) {
	adapters, err := h.getAdapters.Handle()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, adapters)
}

func (h *Handlers) CreateAdapter(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID        string             `json:"agent_id"`
		Name           string             `json:"name"`
		Type           domain.AdapterType `json:"type"`
		ConnectionType string             `json:"connection_type"`
		PlcIP          string             `json:"plc_ip"`
		Port           string             `json:"port"`
		BaudRate       int                `json:"baud_rate"`
		DataBits       int                `json:"data_bits"`
		Parity         string             `json:"parity"`
		StopBits       float32            `json:"stop_bits"`
		Host           string             `json:"host"`
		TCPPort        int                `json:"tcp_port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a, err := h.createAdapter.Handle(command.CreateAdapterCmd{
		AgentID:        req.AgentID,
		Name:           req.Name,
		Type:           req.Type,
		ConnectionType: req.ConnectionType,
		PlcIP:          req.PlcIP,
		Port:           req.Port,
		BaudRate:       req.BaudRate,
		DataBits:       req.DataBits,
		Parity:         req.Parity,
		StopBits:       req.StopBits,
		Host:           req.Host,
		TCPPort:        req.TCPPort,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if a.AgentID != "" {
		h.hub.SendAdapterConf(a.AgentID, infraws.AdapterConfPayload{
			AdapterID:      a.ID,
			Type:           string(a.Type),
			ConnectionType: a.ConnectionType,
			PlcIP:          a.PlcIP,
			Port:           a.Port,
			BaudRate:       a.BaudRate,
			DataBits:       a.DataBits,
			Parity:         a.Parity,
			StopBits:       a.StopBits,
			Host:           a.Host,
			TCPPort:        a.TCPPort,
		})
	}

	if a.Type == domain.SiemensS7 && a.ConnectionType == "usb" && h.startUSBTunnel != nil {
		if _, err := h.startUSBTunnel(a.ID, a.AgentID); err != nil {
			log.Printf("[usb] auto-start failed for adapter %s: %v", a.ID[:8], err)
		}
	}

	h.notifyChanged(a.ID)
	writeJSON(w, http.StatusCreated, a)
}

func (h *Handlers) UpdateAdapter(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	existing, err := h.adapterRepo.FindByID(id)
	if err != nil || existing == nil {
		http.Error(w, "adapter not found", http.StatusNotFound)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(existing); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	existing.ID = id
	if err := h.updateAdapter.Handle(existing); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.notifyChanged(existing.ID)
	if existing.AgentID != "" {
		h.hub.SendAdapterConf(existing.AgentID, infraws.AdapterConfPayload{
			AdapterID:      existing.ID,
			Type:           string(existing.Type),
			ConnectionType: existing.ConnectionType,
			PlcIP:          existing.PlcIP,
			Port:           existing.Port,
			BaudRate:       existing.BaudRate,
			DataBits:       existing.DataBits,
			Parity:         existing.Parity,
			StopBits:       existing.StopBits,
			Host:           existing.Host,
			TCPPort:        existing.TCPPort,
		})
	}
	writeJSON(w, http.StatusOK, existing)
}

func (h *Handlers) DeleteAdapter(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if err := h.deleteAdapter.Handle(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.notifyChanged(id)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) GetTags(w http.ResponseWriter, r *http.Request) {
	all, err := h.getTags.Handle()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	adapterID := r.URL.Query().Get("adapter_id")
	if adapterID == "" {
		writeJSON(w, http.StatusOK, all)
		return
	}
	filtered := make([]*domain.Tag, 0)
	for _, t := range all {
		if t.AdapterID == adapterID {
			filtered = append(filtered, t)
		}
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (h *Handlers) CreateTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AdapterID    string         `json:"adapter_id"`
		Name         string         `json:"name"`
		Type         domain.TagType `json:"type"`
		Address      int            `json:"address"`
		Area         string         `json:"area"`
		DBNumber     int            `json:"db_number"`
		S7Type       string         `json:"s7_type"`
		BitOffset    int            `json:"bit_offset"`
		PollInterval int            `json:"poll_interval"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t, err := h.createTag.Handle(command.CreateTagCmd{
		AdapterID:    req.AdapterID,
		Name:         req.Name,
		Type:         req.Type,
		Address:      req.Address,
		Area:         req.Area,
		DBNumber:     req.DBNumber,
		S7Type:       req.S7Type,
		BitOffset:    req.BitOffset,
		PollInterval: req.PollInterval,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.notifyChanged(t.AdapterID)
	writeJSON(w, http.StatusCreated, t)
}

func (h *Handlers) DeleteTag(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	// Look up adapter ID before deleting so we can notify the poller.
	var adapterID string
	if tags, err := h.getTags.Handle(); err == nil {
		for _, tg := range tags {
			if tg.ID == id {
				adapterID = tg.AdapterID
				break
			}
		}
	}
	if err := h.deleteTag.Handle(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.notifyChanged(adapterID)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) GetTagValues(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	from := time.Now().Add(-24 * time.Hour)
	to := time.Now()
	if s := r.URL.Query().Get("from"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			from = t
		}
	}
	if s := r.URL.Query().Get("to"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			to = t
		}
	}
	values, err := h.getTagValues.Handle(query.GetTagValuesQuery{TagID: id, From: from, To: to})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, values)
}

func (h *Handlers) GetLatestValues(w http.ResponseWriter, r *http.Request) {
	adapterID := mux.Vars(r)["id"]
	values, err := h.getLatestValues.Handle(adapterID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, values)
}

func (h *Handlers) GetTunnels(w http.ResponseWriter, r *http.Request) {
	tunnels, err := h.listTunnels()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, tunnels)
}

func (h *Handlers) CreateTunnel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AdapterID    string `json:"adapter_id"`
		VirtualPort  string `json:"virtual_port"`
		InternalPort string `json:"internal_port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t, err := h.startTunnel(req.AdapterID, req.VirtualPort, req.InternalPort)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *Handlers) StopTunnel(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if err := h.stopTunnel(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) TestConnection(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	a, err := h.adapterRepo.FindByID(id)
	if err != nil || a == nil {
		http.Error(w, "adapter not found", http.StatusNotFound)
		return
	}

	type result struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}

	switch a.Type {
	case domain.SiemensS7:
		if a.ConnectionType == "usb" {
			agents := h.hub.Agents()
			if _, ok := agents[a.AgentID]; ok {
				writeJSON(w, http.StatusOK, result{OK: true, Message: "Agent connected (USB)"})
			} else {
				writeJSON(w, http.StatusOK, result{OK: false, Message: "Agent not connected"})
			}
			return
		}
		port := a.TCPPort
		if port == 0 {
			port = 102
		}
		addr := net.JoinHostPort(a.PlcIP, strconv.Itoa(port))
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			writeJSON(w, http.StatusOK, result{OK: false, Message: err.Error()})
			return
		}
		conn.Close()
		writeJSON(w, http.StatusOK, result{OK: true, Message: "TCP " + addr + " OK"})

	case domain.ModbusTCP:
		port := a.TCPPort
		if port == 0 {
			port = 502
		}
		addr := net.JoinHostPort(a.Host, strconv.Itoa(port))
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			writeJSON(w, http.StatusOK, result{OK: false, Message: err.Error()})
			return
		}
		conn.Close()
		writeJSON(w, http.StatusOK, result{OK: true, Message: "TCP " + addr + " OK"})

	default:
		writeJSON(w, http.StatusOK, result{OK: false, Message: "test not supported for this adapter type"})
	}
}

func (h *Handlers) ComcomStatus(w http.ResponseWriter, r *http.Request) {
	type status struct {
		Installed bool   `json:"installed"`
		Path      string `json:"path,omitempty"`
	}
	installed := h.comcomMgr.IsInstalled()
	var path string
	if installed {
		path = h.comcomMgr.InstallDir()
	}
	writeJSON(w, http.StatusOK, status{Installed: installed, Path: path})
}

func (h *Handlers) ListComPairs(w http.ResponseWriter, r *http.Request) {
	pairs, err := h.comcomMgr.ListPairs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, pairs)
}

func (h *Handlers) CreateComPair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Port1 string `json:"port1"`
		Port2 string `json:"port2"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := h.comcomMgr.CreatePair(req.Port1, req.Port2); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"port1": req.Port1, "port2": req.Port2})
}

func (h *Handlers) AdapterStatus(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if h.usbStatus == nil {
		writeJSON(w, http.StatusOK, AdapterStatusResult{})
		return
	}
	res := h.usbStatus(id)
	if res == nil {
		writeJSON(w, http.StatusOK, AdapterStatusResult{})
		return
	}
	writeJSON(w, http.StatusOK, *res)
}

func (h *Handlers) DeleteComPair(w http.ResponseWriter, r *http.Request) {
	indexStr := mux.Vars(r)["index"]
	index, err := strconv.Atoi(indexStr)
	if err != nil {
		http.Error(w, "invalid index", http.StatusBadRequest)
		return
	}
	if err := h.comcomMgr.RemovePair(index); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
