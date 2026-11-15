package main

import (
	"errors"
	"testing"
)

func TestRunRequiresSenderConfiguration(t *testing.T) {
	if err := run(); err == nil {
		t.Fatal("expected missing sender configuration error")
	}
}

func TestExitCodeReportsRunFailure(t *testing.T) {
	if got := exitCode(errors.New("configuration failure")); got != 1 {
		t.Fatalf("expected failure exit code, got %d", got)
	}
	if got := exitCode(nil); got != 0 {
		t.Fatalf("expected success exit code, got %d", got)
	}
}
