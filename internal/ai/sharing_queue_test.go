package ai

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSharingRecheckedWhenBackgroundWorkStarts(t *testing.T) {
	cfg := &config.Config{}
	cfg.Credentials.Username = "person@example.test"
	cfg.Credentials.Password = "synthetic"
	cfg.Server.Host = "localhost"
	cfg.Server.Port = 993
	cfg.Ollama.Host = "http://localhost:11434"
	cfg.AI.LocalMaxConcurrency = 1
	cfg.AI.BackgroundQueueLimit = 4
	cfg.GrantSharing(true, true, false)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	raw, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	client := raw.(*ManagedClient)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	client.base = &managedStubAI{chatFn: func([]ChatMessage) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return "ok", nil
	}}
	bg := WithPriority(client, PriorityBackground)
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, e := bg.Chat(nil); first <- e }()
	select {
	case <-started:
	case e := <-first:
		t.Fatalf("initial call failed: %v", e)
	case <-time.After(3 * time.Second):
		t.Fatal("initial call blocked")
	}
	go func() { _, e := bg.Chat(nil); second <- e }()
	deadline := time.Now().Add(3 * time.Second)
	for client.AIStatus().QueuedBackgroundCount != 1 {
		if time.Now().After(deadline) {
			t.Fatal("second call did not queue")
		}
		time.Sleep(time.Millisecond)
	}
	next := *cfg
	next.GrantSharing(true, false, false)
	if err := next.Save(path); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err == nil || calls.Load() != 1 {
		t.Fatal("queued work ran after revocation")
	}
	if _, err := client.Chat(nil); err != nil || calls.Load() != 2 {
		t.Fatalf("interactive grant lost: %v", err)
	}
}
