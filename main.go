package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	sutureui "github.com/okysu/suture/internal/ui"
)

func main() {
	cfgPath := flag.String("config", "", "Path to Suture config.json (optional)")
	flag.Parse()

	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		logDir := filepath.Join(cacheDir, "suture")
		_ = os.MkdirAll(logDir, 0o755)
		if f, err := os.OpenFile(filepath.Join(logDir, "suture.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			log.SetOutput(f)
			defer f.Close()
		}
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("suture: load config: %v", err)
	}

	eng, err := engine.New(cfg, *cfgPath, nil)
	if err != nil {
		log.Fatalf("suture: init engine: %v", err)
	}
	defer eng.Close()

	if err := sutureui.Run(eng); err != nil {
		log.Fatalf("suture: ui error: %v", err)
	}
}
