package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/pkg/interactiontransfer"
)

func main() {
	os.Exit(exitCode(run()))
}

func exitCode(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := interactiontransfer.LoadConfigFromEnv()
	if err != nil {
		return err
	}
	sender, err := interactiontransfer.NewSender(cfg)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(cfg.PackageDir)
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tar.zst.age") {
			continue
		}
		if err := sender.Submit(context.Background(), cfg.PackageDir+string(os.PathSeparator)+entry.Name()); err != nil && !errors.Is(err, context.Canceled) {
			// Keep the package for the next timer run. The sender intentionally emits no payload logs.
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
	}
	if err := sender.Reconcile(context.Background()); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}
