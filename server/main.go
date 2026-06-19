package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"plc-bridge/server/app/command"
	"plc-bridge/server/app/query"
	"plc-bridge/server/domain"
	"plc-bridge/server/infrastructure/comcom"
	infrahttp "plc-bridge/server/infrastructure/http"
	"plc-bridge/server/infrastructure/plc"
	infrarelay "plc-bridge/server/infrastructure/relay"
	"plc-bridge/server/infrastructure/storage"
	"plc-bridge/server/infrastructure/tunnel"
	serverusbip "plc-bridge/server/infrastructure/usbip"
	infraws "plc-bridge/server/infrastructure/ws"
	"plc-bridge/server/pkg/config"
)

//go:embed ui/dist
var uiFS embed.FS

func main() {
	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	repo, err := storage.NewSQLiteRepo(cfg.DBPath)
	if err != nil {
		log.Fatalf("db: %v", err)
	}

	adapterRepo := (*adapterRepoAdapter)(repo)
	tagRepo := (*tagRepoAdapter)(repo)
	tagValueRepo := (*tagValueRepoAdapter)(repo)
	tunnelRepo := (*tunnelRepoAdapter)(repo)

	// Install usbipd-win on this PC (needed for vhci virtual USB device).
	serverusbip.Install()

	// onAgentReconnect is set after startUSBTunnel is defined (forward ref).
	var onAgentReconnect func(agentID string)

	hub := infraws.NewHub(
		func(a *domain.Agent) {
			log.Printf("agent connected: %s", a.Name)
			if onAgentReconnect != nil {
				go onAgentReconnect(a.ID)
			}
		},
		func(id string) { log.Printf("agent disconnected: %s", id) },
	)
	go hub.Run()

	tunnelSvc := tunnel.NewService(tunnelRepo, hub)
	comcomMgr := comcom.New(cfg.SetupcPath)

	// Relay bridge mode: connect outbound to relay instead of accepting direct WS connections.
	// Keep reference so we can set the reconnect callback after onAgentReconnect is defined.
	var relayBridge *infrarelay.BridgeClient
	if cfg.RelayURL != "" {
		log.Printf("relay mode: connecting to %s", cfg.RelayURL)
		relayBridge = infrarelay.NewBridgeClient(cfg.RelayURL, hub)
		// Closure captures onAgentReconnect by variable reference — value is set later.
		relayBridge.SetOnReconnect(func(agentID string) {
			if onAgentReconnect != nil {
				onAgentReconnect(agentID)
			}
		})
		go relayBridge.Run()
	}

	createAdapter := command.NewCreateAdapterHandler(adapterRepo)
	deleteAdapter := command.NewDeleteAdapterHandler(adapterRepo)
	updateAdapter := command.NewUpdateAdapterHandler(adapterRepo)
	createTag := command.NewCreateTagHandler(tagRepo)
	deleteTag := command.NewDeleteTagHandler(tagRepo)
	getAdapters := query.NewGetAdaptersHandler(adapterRepo)
	getTags := query.NewGetTagsHandler(tagRepo)
	getTagValues := query.NewGetTagValuesHandler(tagValueRepo)
	getLatest := query.NewGetLatestValuesHandler(tagValueRepo)

	startTunnel := func(adapterID, virtualPort, internalPort string) (*domain.Tunnel, error) {
		a, err := adapterRepo.FindByID(adapterID)
		if err != nil || a == nil {
			return nil, fmt.Errorf("adapter not found")
		}
		return tunnelSvc.Start(adapterID, a.AgentID, virtualPort, internalPort, a.BaudRate)
	}

	// doAttach attempts usbip attach for adapterID/agentID. Safe to call repeatedly.
	doAttach := func(adapterID, agentID string) {
		busID := hub.AgentBusID(agentID)
		if busID == "" {
			busID = "1-9"
			log.Printf("[usb-init] busid not received from agent, using default 1-9  adapter=%s", adapterID[:8])
		}
		log.Printf("[usb-init] AttachVHCIOnPort(3240, %s)  adapter=%s", busID, adapterID[:8])
		if err := serverusbip.AttachVHCIOnPort("3240", busID); err != nil {
			log.Printf("[usb-init] VHCI attach failed  adapter=%s: %v", adapterID[:8], err)
		} else {
			log.Printf("[usb-init] VHCI attach OK  adapter=%s", adapterID[:8])
		}
	}

	startUSBTunnel := func(adapterID, agentID string) (*domain.Tunnel, error) {
		log.Printf("[usb-init] starting USB relay  adapter=%s  agent=%s", adapterID[:8], agentID[:8])
		serverusbip.FreePort3240()
		t, err := tunnelSvc.StartUSB(adapterID, agentID, "3240")
		if err != nil {
			return nil, err
		}
		// Register auto re-attach: fires whenever a VHCI session drops.
		tunnelSvc.SetOnUSBSessionEnd(adapterID, func() {
			log.Printf("[usb-init] session ended — re-attaching in 2s  adapter=%s", adapterID[:8])
			time.Sleep(2 * time.Second)
			doAttach(adapterID, agentID)
		})
		// Small delay — listener bind is synchronous, 300ms is more than enough.
		log.Printf("[usb-init] listener up on :3240  adapter=%s — triggering VHCI attach in 300ms", adapterID[:8])
		go func() {
			time.Sleep(300 * time.Millisecond)
			doAttach(adapterID, agentID)
		}()
		return t, nil
	}

	// When agent (re)connects, restart USB tunnels for its adapters.
	onAgentReconnect = func(agentID string) {
		// Wait a bit for REGISTER message to arrive and busID to be stored.
		time.Sleep(1 * time.Second)
		adapters, err := adapterRepo.FindAll()
		if err != nil {
			return
		}
		for _, a := range adapters {
			if a.AgentID != agentID || a.Type != domain.SiemensS7 {
				continue
			}
			log.Printf("[usb-init] agent reconnected — restarting USB relay  adapter=%s", a.ID[:8])
			if _, err := startUSBTunnel(a.ID, agentID); err != nil {
				log.Printf("[usb-init] restart failed  adapter=%s: %v", a.ID[:8], err)
			}
		}
	}

	usbStatusFn := func(adapterID string) *infrahttp.AdapterStatusResult {
		a, _ := adapterRepo.FindByID(adapterID)
		agents := hub.Agents()
		agentConn := a != nil && func() bool { _, ok := agents[a.AgentID]; return ok }()
		st := tunnelSvc.USBStatus(adapterID)
		if st == nil {
			return &infrahttp.AdapterStatusResult{AgentConnected: agentConn}
		}
		res := &infrahttp.AdapterStatusResult{
			AgentConnected: agentConn,
			TunnelActive:   true,
			VhciConnected:  st.Connected,
			BytesIn:        st.BytesIn,
			BytesOut:       st.BytesOut,
		}
		if st.Connected && !st.ConnectedAt.IsZero() {
			res.ConnectedSec = int64(time.Since(st.ConnectedAt).Seconds())
		}
		if !st.LastActive.IsZero() {
			res.LastActiveSec = int64(time.Since(st.LastActive).Seconds())
		}
		return res
	}

	h := infrahttp.NewHandlers(
		hub, comcomMgr, adapterRepo,
		createAdapter, deleteAdapter, updateAdapter,
		createTag, deleteTag,
		getAdapters, getTags, getTagValues, getLatest,
		startTunnel,
		func(id string) error { return tunnelSvc.Stop(id) },
		func() ([]*domain.Tunnel, error) { return tunnelRepo.FindAll() },
		startUSBTunnel,
		usbStatusFn,
	)

	poller := plc.New(adapterRepo, tagRepo, tagValueRepo)
	h.SetOnAdapterChanged(poller.RefreshAdapter)
	go poller.Start()

	uiSub, err := fs.Sub(uiFS, "ui/dist")
	if err != nil {
		log.Fatalf("ui embed: %v", err)
	}
	router := infrahttp.NewRouter(h, hub, spaHandler{fs: http.FS(uiSub)})

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		ln, lnErr := net.Listen("tcp", fmt.Sprintf(":%d", cfg.HTTPPort))
		if lnErr != nil {
			log.Fatalf("listen: %v", lnErr)
		}
		log.Printf("PLC Bridge Server on :%d", cfg.HTTPPort)
		if err := srv.Serve(noDelayListener{ln}); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	<-quit
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

type spaHandler struct{ fs http.FileSystem }

func (s spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f, err := s.fs.Open(r.URL.Path); err != nil {
		r.URL.Path = "/"
	} else {
		f.Close()
	}
	http.FileServer(s.fs).ServeHTTP(w, r)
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
	return conn, err
}

// repository adapters — satisfy domain interfaces by delegating to SQLiteRepo

type adapterRepoAdapter storage.SQLiteRepo

func (r *adapterRepoAdapter) Save(a *domain.Adapter) error                { return (*storage.SQLiteRepo)(r).Save(a) }
func (r *adapterRepoAdapter) FindAll() ([]*domain.Adapter, error)         { return (*storage.SQLiteRepo)(r).FindAll() }
func (r *adapterRepoAdapter) FindByID(id string) (*domain.Adapter, error) { return (*storage.SQLiteRepo)(r).FindByID(id) }
func (r *adapterRepoAdapter) Update(a *domain.Adapter) error              { return (*storage.SQLiteRepo)(r).Update(a) }
func (r *adapterRepoAdapter) Delete(id string) error                      { return (*storage.SQLiteRepo)(r).Delete(id) }

type tagRepoAdapter storage.SQLiteRepo

func (r *tagRepoAdapter) Save(t *domain.Tag) error                          { return (*storage.SQLiteRepo)(r).SaveTag(t) }
func (r *tagRepoAdapter) FindAll() ([]*domain.Tag, error)                   { return (*storage.SQLiteRepo)(r).FindAllTags() }
func (r *tagRepoAdapter) FindByAdapterID(id string) ([]*domain.Tag, error)  { return (*storage.SQLiteRepo)(r).FindTagsByAdapterID(id) }
func (r *tagRepoAdapter) FindByID(id string) (*domain.Tag, error)           { return (*storage.SQLiteRepo)(r).FindTagByID(id) }
func (r *tagRepoAdapter) Delete(id string) error                            { return (*storage.SQLiteRepo)(r).DeleteTag(id) }

type tagValueRepoAdapter storage.SQLiteRepo

func (r *tagValueRepoAdapter) Save(v *domain.TagValue) error { return (*storage.SQLiteRepo)(r).SaveTagValue(v) }
func (r *tagValueRepoAdapter) FindByTagID(tagID string, from, to time.Time) ([]*domain.TagValue, error) {
	return (*storage.SQLiteRepo)(r).FindByTagID(tagID, from, to)
}
func (r *tagValueRepoAdapter) FindLatest(adapterID string) ([]*domain.TagValue, error) {
	return (*storage.SQLiteRepo)(r).FindLatest(adapterID)
}

type tunnelRepoAdapter storage.SQLiteRepo

func (r *tunnelRepoAdapter) Save(t *domain.Tunnel) error                         { return (*storage.SQLiteRepo)(r).SaveTunnel(t) }
func (r *tunnelRepoAdapter) FindAll() ([]*domain.Tunnel, error)                  { return (*storage.SQLiteRepo)(r).FindAllTunnels() }
func (r *tunnelRepoAdapter) FindByID(id string) (*domain.Tunnel, error)          { return (*storage.SQLiteRepo)(r).FindTunnelByID(id) }
func (r *tunnelRepoAdapter) UpdateStatus(id string, s domain.TunnelStatus) error { return (*storage.SQLiteRepo)(r).UpdateTunnelStatus(id, s) }
func (r *tunnelRepoAdapter) Delete(id string) error                              { return (*storage.SQLiteRepo)(r).DeleteTunnel(id) }
