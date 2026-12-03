package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vinitkumar/github-pr-attention/internal/github"
)

func TestReviewActions(t *testing.T) {
	const head = "0123456789abcdef"
	for _, tc := range []struct {
		action, method, path, payload string
	}{
		{"approve", "POST", "pulls/7/reviews", `{"event":"APPROVE","body":"message","commit_id":"0123456789abcdef"}`},
		{"changes", "POST", "pulls/7/reviews", `{"event":"REQUEST_CHANGES","body":"message","commit_id":"0123456789abcdef"}`},
		{"merge", "PUT", "pulls/7/merge", `{"merge_method":"squash","sha":"0123456789abcdef"}`},
		{"close", "PATCH", "pulls/7", `{"state":"closed"}`},
		{"comment", "POST", "issues/7/comments", `{"body":"message"}`},
	} {
		t.Run(tc.action, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != tc.method || r.URL.Path != "/repos/org/repo/"+tc.path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var got, want map[string]string
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal([]byte(tc.payload), &want); err != nil {
					t.Fatal(err)
				}
				if len(got) != len(want) {
					t.Errorf("unexpected fields: %v", got)
				}
				for k, v := range want {
					if got[k] != v {
						t.Errorf("%s: got %q, want %q", k, got[k], v)
					}
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			client := github.NewClientWithBaseURL("test", server.URL, server.Client())
			_, err := dispatch(context.Background(), client, request{
				Operation: tc.action, Owner: "org", Repo: "repo", Number: 7, Body: "message", Head: head,
			})
			if err != nil || calls != 1 {
				t.Fatalf("calls %d, error %v", calls, err)
			}
		})
	}
}

func TestRejectIncompleteReview(t *testing.T) {
	for _, op := range []string{"approve", "changes", "merge"} {
		_, err := dispatch(context.Background(), nil, request{Operation: op, Owner: "org", Repo: "repo", Number: 42})
		if err == nil {
			t.Errorf("%s accepted a missing head", op)
		}
	}
}
