//go:build darwin && arm64 && cgo

package inspection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

// The child runs through exactly the same sandbox and environment as extraction.
func TestSandboxProbe(t *testing.T) {
	if os.Getenv("HOME") != "/nonexistent" || os.Args[len(os.Args)-2] != "--" {
		return
	}
	target := os.Args[len(os.Args)-1]
	if os.Getenv("HERALD_TEST_SECRET") != "" {
		os.Exit(2)
	}
	if _, err := os.ReadFile(target); err == nil {
		os.Exit(3)
	}
	if err := os.WriteFile(target+".out", []byte("test"), 0600); err == nil {
		os.Exit(4)
	}
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		l.Close()
		os.Exit(5)
	}
	if exec.Command("/usr/bin/true").Run() == nil {
		os.Exit(6)
	}
	fmt.Fprint(os.Stderr, "synthetic diagnostic")
	fmt.Fprint(os.Stdout, "ok")
	if os.Args[2] == "-test.v=false" {
		time.Sleep(5 * time.Second)
	}
	os.Exit(0)
}

func TestRealWorkerIsolation(t *testing.T) {
	t.Setenv("HERALD_TEST_SECRET", "synthetic secret")
	path := t.TempDir() + "/sentinel"
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	probe := func(ctx context.Context, slow bool, max int) ([]byte, error) {
		args := []string{"-test.run=^TestSandboxProbe$"}
		if slow {
			args = append(args, "-test.v=false")
		}
		return run(ctx, "worker", append(args, "--", path), nil, max)
	}
	for _, deadline := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		if !deadline {
			time.AfterFunc(80*time.Millisecond, cancel)
		}
		start := time.Now()
		got, err := probe(ctx, true, 4)
		cancel()
		if len(got) != 0 || !errors.Is(err, errIncomplete) || time.Since(start) > 2*time.Second {
			t.Fatal("worker did not stop cleanly")
		}
	}
	if got, err := probe(t.Context(), false, 1); len(got) > 0 || err == nil {
		t.Fatal("oversized output")
	}
	if got, err := probe(t.Context(), false, 2); err != nil || !bytes.Equal(got, []byte("ok")) || bytes.Contains(got, []byte("synthetic diagnostic")) || bytes.Contains(got, []byte("synthetic secret")) {
		t.Fatal("isolation or recovery failed", err)
	}
	if _, err := os.Stat(path + ".out"); !os.IsNotExist(err) {
		t.Fatal("filesystem escape")
	}
}
