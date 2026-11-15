package main

import (
	"errors"
	"log"
	"time"

	"github.com/QuantumNous/new-api/pkg/interactioncapture"
)

func main() {
	if err := run(); err != nil {
		log.Print("interaction capture stopped")
	}
}

func run() error {
	w, err := interactioncapture.LoadWindow()
	if err != nil {
		return err
	}
	if time.Now().After(w.End.Add(interactioncapture.DrainGrace)) {
		return nil
	}
	return errors.New("capture listener unavailable")
}
