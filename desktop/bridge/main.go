package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"github.com/vinitkumar/github-pr-attention/internal/github"
	"github.com/vinitkumar/github-pr-attention/internal/update"
)

type request struct {
	Operation string
	Owner     string
	Repo      string
	Number    int
	Body      string
	Head      string
}

type reply struct {
	Data  any    `json:"data"`
	Error string `json:"error,omitempty"`
}

func githubToken(ctx context.Context) (string, error) {
	for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return token, nil
		}
	}

	// Finder doesn't inherit the user's shell PATH.
	for _, binary := range []string{"gh", "/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		path, err := exec.LookPath(binary)
		if err != nil {
			continue
		}
		output, err := exec.CommandContext(ctx, path, "auth", "token", "--hostname", "github.com").Output()
		if err == nil && strings.TrimSpace(string(output)) != "" {
			return strings.TrimSpace(string(output)), nil
		}
		break
	}
	return "", errors.New("Sign in with gh auth login on github.com, or launch with GITHUB_TOKEN or GH_TOKEN. Then refresh the inbox.")
}

func dispatch(ctx context.Context, c *github.Client, r request) (any, error) {
	if r.Operation == "inbox" {
		return c.ListAttentionPRs(ctx)
	}
	if r.Owner == "" || r.Repo == "" || r.Number < 1 {
		return nil, errors.New("missing pull request")
	}
	switch r.Operation {
	case "detail":
		return c.GetPullRequest(ctx, r.Owner, r.Repo, r.Number)
	case "files":
		return c.GetPullRequestFiles(ctx, r.Owner, r.Repo, r.Number)
	case "comment":
		return nil, c.AddComment(ctx, r.Owner, r.Repo, r.Number, r.Body)
	case "approve", "changes", "merge":
		if r.Head == "" {
			return nil, errors.New("refresh the pull request before submitting")
		}
		if r.Operation == "merge" {
			return nil, c.MergeAt(ctx, r.Owner, r.Repo, r.Number, r.Head)
		}
		event := github.ReviewApprove
		if r.Operation == "changes" {
			event = github.ReviewRequestChanges
		}
		return nil, c.ReviewAt(ctx, r.Owner, r.Repo, r.Number, event, r.Body, r.Head)
	case "close":
		return nil, c.ClosePullRequest(ctx, r.Owner, r.Repo, r.Number)
	default:
		return nil, fmt.Errorf("unknown operation %q", r.Operation)
	}
}

func execute(input string) reply {
	var req request
	if err := json.Unmarshal([]byte(input), &req); err != nil {
		return reply{Error: err.Error()}
	}
	// Public release checks also work before GitHub sign-in.
	if req.Operation == "auto_update" {
		if !update.Automatic() {
			return reply{Data: ""}
		}
		tag, err := update.Upgrade(context.Background(), update.Desktop)
		if err != nil {
			return reply{Error: err.Error()}
		}
		return reply{Data: tag}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	token, err := githubToken(ctx)
	if err != nil {
		return reply{Error: err.Error()}
	}
	data, err := dispatch(ctx, github.NewClient(token), req)
	if err != nil {
		return reply{Error: err.Error()}
	}
	return reply{Data: data}
}

//export AttentionRequest
func AttentionRequest(input *C.char) *C.char {
	data, err := json.Marshal(execute(C.GoString(input)))
	if err != nil {
		data, _ = json.Marshal(reply{Error: err.Error()})
	}
	return C.CString(string(data))
}

//export AttentionRelease
func AttentionRelease(result *C.char) {
	C.free(unsafe.Pointer(result))
}

func main() {}
