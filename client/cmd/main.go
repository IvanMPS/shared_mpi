package main

import (
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"plc-bridge/client/infrastructure/serial"
	"plc-bridge/client/infrastructure/usbip"
	"plc-bridge/client/infrastructure/ws"
	"plc-bridge/client/pkg/config"
)

func main() {
	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	log.Printf("PLC Bridge Agent  id=%s  server=%s", cfg.AgentID, cfg.ServerURL)

	// Check usbipd-win installation (needed for USB/IP relay with Siemens adapters).
	// Requires administrator privileges on first run to install the driver.
	usbip.CheckAndSetup()

	conn := ws.NewConnection(cfg.ServerURL, cfg.AgentID, cfg.Name)
	busID := usbip.BoundBusID()
	if busID == "" && cfg.UsbBusID != "" {
		log.Printf("[agent] USB bus-id not auto-detected, using config override: %s", cfg.UsbBusID)
		busID = cfg.UsbBusID
		// Bind manually specified bus-id in case CheckAndSetup missed it.
		if err := usbip.BindBusID(cfg.UsbBusID); err != nil {
			log.Printf("[agent] bind %s: %v", cfg.UsbBusID, err)
		}
	}
	if busID != "" {
		log.Printf("[agent] USB bus-id=%s will be sent to server on connect", busID)
		conn.SetUsbBusID(busID)
	} else {
		log.Println("[agent] WARNING: no USB bus-id — server VHCI attach will fail. " +
			"Set 'usb_bus_id' in config.json or plug in the Siemens adapter.")
	}

	// adapterPorts tracks open serial ports per adapterID.
	type portEntry struct {
		port     *serial.Port
		fromConn chan ws.TunnelMsg // data coming from server → write to COM
	}
	ports := make(map[string]*portEntry)
	var portsMu sync.Mutex

	// usbConns tracks active USB/IP connectors per adapterID.
	usbConns := make(map[string]*usbip.Connector)
	var usbConnsMu sync.Mutex

	// When server sends new adapter config — open the corresponding serial port.
	go func() {
		for conf := range conn.AdapterConf() {
			portsMu.Lock()
			if _, exists := ports[conf.AdapterID]; exists {
				portsMu.Unlock()
				continue
			}

			// Siemens S7 adapters use USB/IP or Ethernet — no serial port to open.
			if conf.Type == "siemens_s7" {
				log.Printf("[adapter] %s  type=siemens_s7  conn=%s  plc_ip=%s — serial port not used",
					conf.AdapterID[:8], conf.ConnectionType, conf.PlcIP)
				portsMu.Unlock()
				continue
			}

			if conf.Port == "" {
				log.Printf("[adapter] %s  type=%s — port is empty, skipping", conf.AdapterID[:8], conf.Type)
				portsMu.Unlock()
				continue
			}

			p, err := serial.Open(conf.Port, conf.BaudRate, conf.DataBits, conf.Parity, conf.StopBits)
			if err != nil {
				log.Printf("[adapter] open port %s for %s: %v", conf.Port, conf.AdapterID[:8], err)
				portsMu.Unlock()
				continue
			}
			log.Printf("[adapter] opened port %s for %s", conf.Port, conf.AdapterID[:8])
			fromConnCh := make(chan ws.TunnelMsg, 256)
			entry := &portEntry{port: p, fromConn: fromConnCh}
			ports[conf.AdapterID] = entry
			portsMu.Unlock()

			// Write loop: server→COM
			go func(adapterID string, e *portEntry) {
				for msg := range e.fromConn {
					if _, err := e.port.Write(msg.Data); err != nil {
						log.Printf("serial write adapter %s: %v", adapterID, err)
					}
				}
			}(conf.AdapterID, entry)

			// Read loop: COM→server
			go func(adapterID string, e *portEntry) {
				buf := make([]byte, 4096)
				for {
					n, err := e.port.Read(buf)
					if err != nil {
						time.Sleep(50 * time.Millisecond)
						continue
					}
					if n == 0 {
						continue
					}
					data := make([]byte, n)
					copy(data, buf[:n])
					conn.TunnelIn <- ws.TunnelMsg{AdapterID: adapterID, Data: data}
				}
			}(conf.AdapterID, entry)
		}
	}()

	// Single goroutine handles USB_CONNECT/DISCONNECT and all data routing.
	// This eliminates the race condition where TunnelData for a USB adapter
	// arrives before USB_CONNECT is processed and the connector added to usbConns.
	// pending buffers data that arrives before the connector is created.
	go func() {
		pending := make(map[string][]ws.TunnelMsg)
		for {
			select {
			case adapterID := <-conn.UsbConnect():
				log.Printf("[usbip] ← USB_CONNECT received  adapter=%s", adapterID[:8])
				usbConnsMu.Lock()
				// Always replace any existing connector: the server may have restarted
				// without sending USB_DISCONNECT, leaving a stale connector behind.
				if old, exists := usbConns[adapterID]; exists {
					log.Printf("[usbip] USB_CONNECT: stopping stale connector  adapter=%s", adapterID[:8])
					delete(usbConns, adapterID)
					old.Stop()
					// НЕ вызываем RebindAdapter здесь: он гоняется параллельно с новым
					// коннектором и может убить OP_REQ_IMPORT handshake. usbipd-win4
					// автоматически сбрасывает устройство в Shared когда TCP-соединение
					// старого коннектора закрывается; retry-loop коннектора закрывает gap.
				}
				c := usbip.NewConnector(adapterID, "3240", conn)
				// Когда коннектор завершается — только убираем из map.
				// НЕ вызываем RebindAdapter: если VHCI-сессия ещё активна, detach
				// уничтожает её в usbipd, а VHCI не знает об этом → TIA Portal "System error".
				// RebindAdapter вызывается только из USB_DISCONNECT (штатный конец сессии)
				// и overflow-обработчика (принудительный сброс).
				c.SetOnDone(func() {
					usbConnsMu.Lock()
					if usbConns[adapterID] == c {
						delete(usbConns, adapterID)
					}
					usbConnsMu.Unlock()
				})
				usbConns[adapterID] = c
				// Flush any data that arrived before the connector was created.
				for _, m := range pending[adapterID] {
					select {
					case c.FromConn() <- m:
					default:
						log.Printf("[usbip] adapter=%s pending flush: frame dropped (buffer full)", adapterID[:8])
					}
				}
				delete(pending, adapterID)
				usbConnsMu.Unlock()
				log.Printf("[usbip] connector created, starting dial  adapter=%s", adapterID[:8])
				go c.Start()

			case adapterID := <-conn.UsbDisconnect():
				log.Printf("[usbip] ← USB_DISCONNECT received  adapter=%s", adapterID[:8])
				usbConnsMu.Lock()
				if c, ok := usbConns[adapterID]; ok {
					delete(usbConns, adapterID)
					c.Stop()
					log.Printf("[usbip] connector stopped  adapter=%s", adapterID[:8])
				}
				delete(pending, adapterID)
				usbConnsMu.Unlock()
				// Reset usbipd state Attached → Shared so the next import succeeds.
				go usbip.RebindAdapter()

			case msg := <-conn.TunnelOut:
				// Serial port?
				portsMu.Lock()
				entry, ok := ports[msg.AdapterID]
				portsMu.Unlock()
				if ok {
					select {
					case entry.fromConn <- msg:
					default:
						log.Printf("[serial] adapter=%s Tx buffer full — frame dropped", msg.AdapterID[:8])
					}
					continue
				}
				// USB connector?
				usbConnsMu.Lock()
				uc, ok := usbConns[msg.AdapterID]
				usbConnsMu.Unlock()
				if ok {
					select {
					case uc.FromConn() <- msg:
					default:
						// USB/IP byte stream is unrecoverable on frame loss — close and reattach.
						log.Printf("[usbip] adapter=%s Tx buffer full — closing connector to force reattach", msg.AdapterID[:8])
						go func(c *usbip.Connector, id string) {
							usbConnsMu.Lock()
							if usbConns[id] == c {
								delete(usbConns, id)
							}
							usbConnsMu.Unlock()
							c.Stop()
							usbip.RebindAdapter()
						}(uc, msg.AdapterID)
					}
				} else {
					// Connector not yet created — buffer until USB_CONNECT is processed.
					q := pending[msg.AdapterID]
					if len(q) < 512 {
						pending[msg.AdapterID] = append(q, msg)
					}
				}
			}
		}
	}()

	go conn.Run()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	conn.Stop()
	portsMu.Lock()
	for _, e := range ports {
		e.port.Close()
	}
	portsMu.Unlock()
	log.Println("agent stopped")
}
