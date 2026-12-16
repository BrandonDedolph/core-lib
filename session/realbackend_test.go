package session

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// RealBackend's setters change what its next job reads.
func TestRealBackendSetters(t *testing.T) {
	b := NewRealBackend("")
	b.SetBackupDir("/x/backups")
	b.SetMinArtPx(1000)
	if b.backupDir() != "/x/backups" || b.minArtPx() != 1000 {
		t.Errorf("backupDir %q minArt %d", b.backupDir(), b.minArtPx())
	}
}

// Look for covers on the internet, off, at the backend: no art client (an
// untyped nil, which the librarian reads as folder covers only), and a
// candidate's thumbnail is not fetched.
func TestRealBackendOffline(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	b := &RealBackend{HTTP: srv.Client()}
	if b.artClient() == nil {
		t.Fatal("online: no art client")
	}
	b.SetOnlineArt(false)
	if c := b.artClient(); c != nil {
		t.Errorf("offline: art client %#v, want nil", c)
	}
	if _, err := b.FetchThumb(context.Background(), srv.URL+"/thumb.jpg"); !errors.Is(err, ErrNoThumb) {
		t.Errorf("offline FetchThumb = %v, want ErrNoThumb", err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("%d request(s) with the internet off", n)
	}
}
