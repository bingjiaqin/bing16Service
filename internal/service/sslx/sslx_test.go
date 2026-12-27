package sslx

import (
	"bing16Service/internal/interface/git"
	"bytes"
	"encoding/json"
	"errors"
	"github.com/spf13/viper"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPublish(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("integration test requires git")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "local")
	remote := filepath.Join(root, "remote.git")
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "--bare", "-b", "main", remote)
	run("clone", remote, dir)
	g := func(args ...string) string { return run(append([]string{"-C", dir}, args...)...) }
	g("config", "user.name", "test")
	g("config", "user.email", "test@example.invalid")
	viper.Set("project.workspace", dir)
	defer viper.Reset()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, path), prefix+`[{"year":"2026","lists":[]}]`)
	g("add", path)
	g("commit", "-m", "initial")
	g("push", "origin", "main")
	write(filepath.Join(dir, "other"), "unrelated")
	g("add", "other")
	const a = "1111111111111111"
	const b = "2222222222222222"
	hook := filepath.Join(remote, "hooks", "pre-receive")
	write(hook, "#!/bin/sh\nexit 1\n")
	if Add("hello", a) == nil {
		t.Fatal("push should fail")
	}
	if g("status", "--porcelain") != "A  other" || g("rev-parse", "HEAD") != g("rev-parse", "origin/main") {
		t.Fatal("failed push changed checkout")
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, id := range []string{a, b, a, b} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			data := "hello"
			if id == b {
				data = "world"
			}
			if err := Add(data, id); err != nil {
				t.Error(err)
			}
		}(id)
	}
	wg.Wait()
	if !errors.Is(Add("different", a), git.ErrConflict) {
		t.Fatal("expected conflict")
	}
	if g("rev-list", "--count", "origin/main") != "3" || g("ls-tree", "--name-only", "HEAD", "other") != "" {
		t.Fatal("unexpected commits")
	}
	body := strings.TrimPrefix(g("show", "HEAD:"+path), prefix)
	if !json.Valid([]byte(body)) || strings.Count(body, "hello") != 1 || strings.Count(body, "world") != 1 {
		t.Fatal(body)
	}
	write(filepath.Join(dir, path), "local draft")
	if Add("no", "") == nil {
		t.Fatal("overwrote local edit")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, path))
	if !bytes.Equal(raw, []byte("local draft")) {
		t.Fatal("lost edit")
	}
}

func TestRemoteAdvance(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	root := t.TempDir()
	g := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	g("init", "--bare", "-b", "main", "remote")
	g("clone", "remote", "editor")
	g("clone", "remote", "service")
	for _, dir := range []string{"editor", "service"} {
		g("-C", dir, "config", "user.name", "test")
		g("-C", dir, "config", "user.email", "test@example.invalid")
	}
	publish := func(data string) {
		if err := os.WriteFile(filepath.Join(root, "editor", "data"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		g("-C", "editor", "add", "data")
		g("-C", "editor", "commit", "-m", "external change")
		g("-C", "editor", "push", "origin", "main")
	}
	publish("base")
	n := 0
	err := git.Publish(filepath.Join(root, "service"), "data", "test-remote-advance", "hash", func(data []byte) ([]byte, error) {
		n++
		if n == 1 {
			publish("external")
		}
		return append(data, []byte(" plus local")...), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || g("-C", "remote", "show", "main:data") != "external plus local" {
		t.Fatal("lost external change")
	}
}
