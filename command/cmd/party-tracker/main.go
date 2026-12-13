package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/suraj-singh12/gnss-android-tracking/command/internal/core"
	"github.com/suraj-singh12/gnss-android-tracking/command/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	database := flag.String("db", filepath.Join(dir, "party-tracker", "command.sqlite"), "local SQLite file (back up while Command is stopped)")
	ingest := flag.String("ingest-listen", ":8080", "LAN phone ingestion address")
	local := flag.String("dashboard-listen", "127.0.0.1:8081", "local dashboard/control address")
	batchBytes := flag.Int("history-batch-bytes", 65536, "negotiated history ceiling: 65536/131072/262144/524288/1048576/2097152; default preserves priority latency")
	enhancedMap := flag.Bool("enhanced-map", false, "controlled review opt-in: enable enhanced (Format 2) offline map rendering in the LIVE dashboard; default off preserves the legacy experience")
	previewTiles := flag.String("map-preview-tiles", core.DefaultPreviewTiles, "Get a Map geographic preview tiles (interactive viewing only, never stored); empty disables the online preview")
	flag.Parse()
	store, err := core.OpenWithBatchLimit(*database, *batchBytes)
	if err != nil {
		return err
	}
	defer store.Close()
	store.SetEnhancedMapEnabled(*enhancedMap)
	if err := store.SetPreviewTiles(*previewTiles); err != nil {
		return err
	}
	// Optional native preparation pack detection (#97): absence disables only
	// enhanced preparation; map viewing/import and every operational path are
	// unaffected. Corrupt or foreign-target packs are reported, never fatal.
	store.SweepPrepJobRows()
	if active := store.ActivePrepPackSummary(); active != "" {
		log.Printf("preparation pack: %s", active)
	}
	phone, err := net.Listen("tcp", *ingest)
	if err != nil {
		return err
	}
	defer phone.Close()
	ui, err := net.Listen("tcp", *local)
	if err != nil {
		return err
	}
	defer ui.Close()
	servers := []*http.Server{{Handler: store.IngestHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}, {Handler: store.LocalHandler(web.Handler()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fail := make(chan error, 2)
	go func() { fail <- servers[0].Serve(phone) }()
	go func() { fail <- servers[1].Serve(ui) }()
	log.Printf("Command dashboard http://%s; phone ingestion %s; SQLite %s; enhanced map rendering %s", ui.Addr(), phone.Addr(), *database, map[bool]string{true: "enabled (controlled review)", false: "off (legacy)"}[*enhancedMap])
	select {
	case <-ctx.Done():
	case err = <-fail:
		if err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("server: %w", err)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, server := range servers {
		if err = server.Shutdown(shutdown); err != nil {
			return err
		}
	}
	return nil
}
