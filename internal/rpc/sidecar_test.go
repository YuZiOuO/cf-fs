package rpc

import (
	"context"
	"testing"
	"time"
)

func TestEmbeddedSidecarHandshakeAndExit(t *testing.T) {
	m, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := m.Client.AuthStatusWithBodyWithResponse(c, "application/json", nil)
	if err != nil {
		_ = m.Close()
		t.Fatal(err)
	}
	if r.StatusCode() != 200 {
		_ = m.Close()
		t.Fatalf("auth status: %d %s", r.StatusCode(), r.Body)
	}
	if m.Version == "" {
		_ = m.Close()
		t.Fatal("sidecar handshake did not include version")
	}
	if err := m.Close(); err != nil {
		t.Fatalf("sidecar exit: %v", err)
	}
}
