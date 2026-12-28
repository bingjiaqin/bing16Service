// Package git publishes a single file without staging or overwriting local edits.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var writers sync.Mutex
var ErrConflict = errors.New("request ID already used for another payload")

// Serialize both routes that access the same checkout in this service.
func WithWriter(f func() error) error {
	writers.Lock()
	defer writers.Unlock()
	return f()
}

func Publish(dir, path, id, digest string, edit func([]byte) ([]byte, error)) error {
	_, err := PublishFile(dir, path, id, digest, false, edit)
	return err
}

func PublishFile(dir, path, id, digest string, allowNew bool, edit func([]byte) ([]byte, error)) (string, error) {
	var sha string
	err := WithWriter(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		tmp, err := os.MkdirTemp("", "blog-index-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		run := func(index bool, input []byte, args ...string) (string, error) {
			cmd := exec.CommandContext(ctx, "git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
			if index {
				cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"))
			}
			cmd.Stdin = bytes.NewReader(input)
			out, err := cmd.Output()
			if err != nil {
				return "", fmt.Errorf("git %s: %w", args[0], err)
			}
			return strings.TrimSuffix(string(out), "\n"), nil
		}
		git := func(args ...string) (string, error) { return run(false, nil, args...) }
		const remote = "refs/remotes/origin/main"
		marker := "Bing16-Request: " + id + ":"
		for attempt := 0; attempt < 3; attempt++ {
			if _, err = git("fetch", "--quiet", "origin", "main"); err != nil {
				return err
			}
			base, err := git("rev-parse", remote)
			if err != nil {
				return err
			}
			// Only fast-forward, never discard local work or push unrelated commits.
			branch, err := git("branch", "--show-current")
			if err != nil || branch != "main" {
				return errors.New("expected main branch")
			}
			if _, err = git("merge", "--ff-only", base); err != nil {
				return err
			}
			head, err := git("rev-parse", "HEAD")
			if err != nil || head != base {
				return errors.New("local commits need review")
			}
			if id != "" {
				msg, err := git("log", "-1", "--fixed-strings", "--grep="+marker, "--format=%B", base)
				if err != nil {
					return err
				}
				if msg != "" {
					if strings.HasSuffix(strings.TrimSpace(msg), marker+digest) {
						sha, err = git("log", "-1", "--fixed-strings", "--grep="+marker, "--format=%H", base)
						if err != nil {
							return err
						}
						return nil
					}
					return ErrConflict
				}
			}
			if attempt == 2 {
				break
			}
			dirty, err := git("status", "--porcelain", "--", path)
			if err != nil || dirty != "" {
				return errors.New("uncommitted changes to target file")
			}
			data, err := os.ReadFile(filepath.Join(dir, path))
			if allowNew && errors.Is(err, os.ErrNotExist) {
				data = nil
				err = nil
			}
			if err != nil {
				return err
			}
			next, err := edit(data)
			if err != nil {
				return err
			}
			blob, err := run(false, next, "hash-object", "-w", "--stdin")
			if err != nil {
				return err
			}
			if _, err = run(true, nil, "read-tree", base); err != nil {
				return err
			}
			if _, err = run(true, nil, "update-index", "--add", "--cacheinfo", "100644", blob, path); err != nil {
				return err
			}
			tree, err := run(true, nil, "write-tree")
			if err != nil {
				return err
			}
			message := "add sslx content"
			if allowNew {
				message = "publish " + path
			}
			if id != "" {
				message += "\n\n" + marker + digest
			}
			commit, err := git("commit-tree", tree, "-p", base, "-m", message)
			if err != nil {
				return err
			}
			if _, err = git("push", "origin", commit+":refs/heads/main"); err == nil {
				sha = commit
				_, err = git("merge", "--ff-only", commit)
				return err
			}
			// Legacy clients cannot safely replay after an ambiguous push.
			if id == "" {
				return err
			}
		}
		return errors.New("push not confirmed after retry")
	})
	return sha, err
}
