package platform

import (
	"bytes"
	"errors"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

func TestDeriveKeySeparatesPurposes(t *testing.T) {
	key := bytes.Repeat([]byte{7}, config.KeyLen)
	links := deriveKey(key, "storage.fs signed links")

	if len(links) != config.KeyLen {
		t.Fatalf("derived key is %d bytes, want %d", len(links), config.KeyLen)
	}
	if bytes.Equal(links, key) {
		t.Error("the derived key is the configured key itself")
	}
	if !bytes.Equal(links, deriveKey(key, "storage.fs signed links")) {
		t.Error("the same key and purpose gave two different keys: every process must derive the same one")
	}
	if bytes.Equal(links, deriveKey(key, "something else")) {
		t.Error("two purposes share a key")
	}
	if bytes.Equal(links, deriveKey(bytes.Repeat([]byte{8}, config.KeyLen), "storage.fs signed links")) {
		t.Error("two configured keys derive the same key")
	}
}

func TestLocalFilesBaseURL(t *testing.T) {
	cfg := config.ForTest()
	// Without a media address, files are reached through the web application's
	// proxy, on the web origin.
	if got := localFilesBaseURL(cfg); got != "/api/v1/files" {
		t.Errorf("default base URL = %q, want /api/v1/files", got)
	}
	cfg.MediaPublicBaseURL = "http://localhost:8080/v1/files"
	if got := localFilesBaseURL(cfg); got != cfg.MediaPublicBaseURL {
		t.Errorf("base URL = %q, want the configured media address", got)
	}
}

func TestResourcesAreReleasedOnceNewestFirst(t *testing.T) {
	var order []string
	broken := errors.New("the limiter would not close")
	r := &resources{}
	r.add(func() error { order = append(order, "pool"); return nil })
	r.add(func() error { order = append(order, "limiter"); return broken })
	r.add(func() error { order = append(order, "hub"); return nil })

	if err := r.release(); !errors.Is(err, broken) {
		t.Errorf("release = %v, want the closer's failure", err)
	}
	if got := len(order); got != 3 || order[0] != "hub" || order[2] != "pool" {
		t.Errorf("release order = %v, want hub, limiter, pool: a failure must not stop the rest", order)
	}
	if err := r.release(); err != nil || len(order) != 3 {
		t.Errorf("a second release = %v and ran closers again (%v)", err, order)
	}
	// A Deps that was never built has nothing to close.
	if err := (Deps{}).Close(); err != nil {
		t.Errorf("closing an empty Deps = %v", err)
	}
}
