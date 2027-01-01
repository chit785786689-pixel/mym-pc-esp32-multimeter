package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const appVersion = "2.0.0"

//go:embed all:ui
var uiFS embed.FS

//go:embed firmware/esp32s3_multimeter/esp32s3_multimeter.ino
var firmwareSource string

type appServer struct {
	store     *Store
	meter     *MeterManager
	baseURL   string
	cancel    context.CancelFunc
	noAutoEnd bool

	mu       sync.Mutex
	byeTimer *time.Timer
}

func (a *appServer) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		a.cancelPendingShutdown()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"app":     "MYM-PC ESP32-S3 Multimeter (JTX A9 Edition)",
			"version": appVersion,
		})
	})

	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		a.cancelPendingShutdown()
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/bye", func(w http.ResponseWriter, r *http.Request) {
		// Only schedule shutdown when main window closes (overlay does not trigger bye)
		if !a.noAutoEnd {
			a.scheduleShutdown(2500 * time.Millisecond)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/ports", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ports := listSerialPorts()
		if ports == nil {
			ports = []SerialPortInfo{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ports":     ports,
			"last_port": a.store.Get().LastPort,
		})
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(a.meter.Status())
	})

	mux.HandleFunc("/api/connect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Port string `json:"port"`
			Baud int    `json:"baud"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if err := a.meter.Connect(req.Port, req.Baud); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": a.meter.Status()})
	})

	mux.HandleFunc("/api/disconnect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		a.meter.Disconnect()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": a.meter.Status()})
	})

	mux.HandleFunc("/api/demo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		a.meter.StartDemo()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": a.meter.Status()})
	})

	// High-speed scan rate control (10ms = 100Hz JTX A9 speed, 20ms = 50Hz, 50ms = 20Hz)
	mux.HandleFunc("/api/rate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Ms int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		a.meter.SetRateMs(req.Ms)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "rate_ms": a.meter.Status().RateMs})
	})

	// Auto-Trigger Diode Scanner Controls
	mux.HandleFunc("/api/autotrigger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
			Clear   bool  `json:"clear"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if req.Enabled != nil {
			a.meter.SetAutoTrigger(*req.Enabled)
		}
		if req.Clear {
			a.meter.ClearAutoHistory()
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})

	// Power / mAh / mWh / Timer controls
	mux.HandleFunc("/api/energy/reset", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		a.meter.ResetEnergy()
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/energy/toggle", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		running := a.meter.ToggleEnergy()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "running": running})
	})

	// Transparent Always-On-Top Floating HUD Overlay Controls (Borneo / ZXW Overlay)
	mux.HandleFunc("/api/overlay/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(getOverlayStatus())
	})

	mux.HandleFunc("/api/overlay/open", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		opts := OverlayOptions{Opacity: 0.82, Topmost: true, ClickThrough: false}
		if r.Body != nil {
			_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&opts)
		}
		ok := openOverlayWindow(a.baseURL, opts)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "overlay": getOverlayStatus()})
	})

	mux.HandleFunc("/api/overlay/style", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var opts OverlayOptions
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&opts); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		ok := updateOverlayStyle(opts)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "overlay": getOverlayStatus()})
	})

	mux.HandleFunc("/api/overlay/close", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ok := closeOverlayWindow()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(a.store.Get())
		case http.MethodPost:
			var cal Calibration
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&cal); err != nil {
				http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
				return
			}
			if err := a.store.SaveCalibration(cal); err != nil {
				http.Error(w, `{"error":"save failed"}`, http.StatusInternalServerError)
				return
			}
			if cal.HwBuzzer {
				_ = a.meter.SendCommand("BUZZ:1")
			} else {
				_ = a.meter.SendCommand("BUZZ:0")
			}
			_ = a.meter.SendCommand(fmt.Sprintf("SHORTMV:%.0f", cal.DiodeShortMv))
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "calibration": cal})
		default:
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/profiles", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		var profiles []BoardProfile
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&profiles); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if err := a.store.SaveBoardProfiles(profiles); err != nil {
			http.Error(w, `{"error":"save failed"}`, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/firmware.ino", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", `attachment; filename="esp32s3_multimeter.ino"`)
		}
		_, _ = w.Write([]byte(firmwareSource))
	})

	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		ch := a.meter.Subscribe()
		defer a.meter.Unsubscribe(ch)

		if last := a.meter.LastReading(); last != nil {
			if b, err := json.Marshal(last); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			}
		}

		keepalive := time.NewTicker(10 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case reading := <-ch:
				b, err := json.Marshal(reading)
				if err != nil {
					continue
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			}
		}
	})
}

func (a *appServer) cancelPendingShutdown() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byeTimer != nil {
		a.byeTimer.Stop()
		a.byeTimer = nil
	}
}

func (a *appServer) scheduleShutdown(delay time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byeTimer != nil {
		a.byeTimer.Stop()
	}
	a.byeTimer = time.AfterFunc(delay, func() {
		closeOverlayWindow()
		a.meter.Disconnect()
		a.cancel()
	})
}

func main() {
	noOpen := flag.Bool("no-open", false, "Do not automatically open the app window")
	noAutoEnd := flag.Bool("no-auto-exit", false, "Keep server running after window closes")
	port := flag.Int("port", 0, "Local HTTP port (0 = auto-select free port)")
	flag.Parse()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("Failed to bind local port %s: %v", addr, err)
	}
	actualURL := "http://" + ln.Addr().String()

	uiSub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		log.Fatalf("Failed to load embedded UI: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	store := NewStore("")
	meter := NewMeterManager(store)
	defer meter.Disconnect()

	mux := http.NewServeMux()
	srv := &appServer{
		store:     store,
		meter:     meter,
		baseURL:   actualURL,
		cancel:    cancel,
		noAutoEnd: *noAutoEnd,
	}
	srv.registerRoutes(mux)
	mux.Handle("/", http.FileServer(http.FS(uiSub)))

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if !*noOpen {
			time.Sleep(180 * time.Millisecond)
			openAppWindow(actualURL)
		}
	}()

	go func() {
		<-ctx.Done()
		closeOverlayWindow()
		meter.Disconnect()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = httpServer.Shutdown(shutCtx)
	}()

	log.Printf("MYM-PC ESP32-S3 Multimeter v%s listening on %s", appVersion, actualURL)
	if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server error: %v", err)
	}
}
