package dispatch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDependencyUnlockAndLocks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	nodes := []Node{{"a", nil, []string{"cad"}}, {"b", nil, nil}, {"c", []string{"a"}, nil}, {"d", nil, []string{"cad"}}}
	starts := make(chan string, 4)
	gates := map[string]chan struct{}{}
	for _, n := range nodes {
		gates[n.ID] = make(chan struct{})
	}
	finished := make(chan error, 1)
	go func() {
		_, err := Run(ctx, nodes, 2, func(_ context.Context, id string) error { starts <- id; return nil }, func(ctx context.Context, id string) error {
			select {
			case <-gates[id]:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		finished <- err
	}()
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case id := <-starts:
			seen[id] = true
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !seen["a"] || !seen["b"] {
		t.Fatal(seen)
	}
	close(gates["b"])
	select {
	case id := <-starts:
		t.Fatalf("%s started before a passed verification", id)
	case <-time.After(20 * time.Millisecond):
	}
	close(gates["a"])
	close(gates["c"])
	close(gates["d"])
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}
func TestFailureIsolatesDescendantsAndCyclesFailBeforeExecution(t *testing.T) {
	run := func(_ context.Context, _ string) error { return nil }
	verify := func(_ context.Context, id string) error {
		if id == "bad" {
			return errors.New("wrong artifact")
		}
		return nil
	}
	states, err := Run(context.Background(), []Node{{"bad", nil, nil}, {"child", []string{"bad"}, nil}, {"other", nil, nil}}, 2, run, verify)
	if err == nil || states["bad"].State != "failed" || states["child"].State != "blocked" || states["other"].State != "succeeded" {
		t.Fatal(states, err)
	}
	_, err = Run(context.Background(), []Node{{"free", nil, nil}, {"cycle", []string{"cycle"}, nil}}, 2, func(context.Context, string) error { t.Error("ran before validating graph"); return nil }, verify)
	if err == nil {
		t.Fatal("cycle accepted")
	}
}

// A diamond ensures all affected paths reopen, including an active sibling
// whose stale completion arrives after the issue. Unrelated work stays accepted.
func TestManagedRepairDrainsAndRechecksDescendants(t *testing.T) {
	nodes := []Node{{ID: "root"}, {ID: "left", DependsOn: []string{"root"}}, {ID: "right", DependsOn: []string{"root"}}, {ID: "reporter", DependsOn: []string{"left"}}, {ID: "sink", DependsOn: []string{"right", "reporter"}}, {ID: "other"}}
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	visits := map[string]int{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	states, err := RunWithFeedback(ctx, nodes, 3, func(ctx context.Context, id string, notice Feedback) (string, error) {
		mu.Lock()
		visits[id]++
		n := visits[id]
		mu.Unlock()
		if n == 2 && !strings.Contains(notice.Detail, "bad upstream units") {
			return "", errors.New("missing original report")
		}
		if (len(notice.OwnDefects) > 0) != (id == "root" && n == 2) {
			return "", errors.New("incorrect root cause attribution")
		}
		if id == "right" && n == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		if id == "reporter" && n == 1 {
			<-started
			time.AfterFunc(20*time.Millisecond, func() { close(release) })
			return "", &UpstreamIssue{"root", "bad upstream units"}
		}
		if id == "root" && n == 2 {
			select {
			case <-release:
			default:
				return "", errors.New("started repair before stale work drained")
			}
		}
		return "confirmed", nil
	})
	if err != nil {
		t.Fatal(states, err)
	}
	for _, id := range []string{"root", "left", "right", "reporter", "sink", "other"} {
		want := 2
		if id == "sink" || id == "other" {
			want = 1
		}
		if visits[id] != want || states[id].State != "succeeded" {
			t.Fatalf("%s: visits %v, states %v", id, visits, states)
		}
	}
}
