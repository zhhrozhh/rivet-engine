// Package dispatch releases compiled graph nodes only after successful verification.
package dispatch

import (
	"context"
	"fmt"
)

type Node struct {
	ID        string
	DependsOn []string `json:"depends_on"`
	Locks     []string `json:"exclusive_locks"`
}
type Outcome struct {
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}
type Stage func(context.Context, string) error

func Run(ctx context.Context, nodes []Node, limit int, execute, verify Stage) (map[string]Outcome, error) {
	if limit < 1 || len(nodes) == 0 {
		return nil, fmt.Errorf("expected tasks and positive concurrency")
	}
	states := map[string]Outcome{}
	children := map[string][]string{}
	remaining := map[string]int{}
	for _, n := range nodes {
		if _, ok := states[n.ID]; ok || n.ID == "" {
			return nil, fmt.Errorf("empty or duplicate task ID %q", n.ID)
		}
		states[n.ID] = Outcome{State: "pending"}
	}
	var ready []string
	for _, n := range nodes {
		seen := map[string]bool{}
		for _, p := range n.DependsOn {
			if _, ok := states[p]; !ok || seen[p] {
				return nil, fmt.Errorf("%s: invalid dependency %q", n.ID, p)
			}
			seen[p] = true
			children[p] = append(children[p], n.ID)
		}
		remaining[n.ID] = len(seen)
		if len(seen) == 0 {
			ready = append(ready, n.ID)
		}
	}
	// Validate even disconnected cycles before any worker produces side effects.
	for i := 0; i < len(ready); i++ {
		for _, child := range children[ready[i]] {
			remaining[child]--
			if remaining[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	if len(ready) != len(nodes) {
		return nil, fmt.Errorf("cyclic dependency graph")
	}
	type completion struct {
		node    Node
		outcome Outcome
	}
	done := make(chan completion, limit)
	locks := map[string]bool{}
	active := 0
	for {
		if ctx.Err() != nil && active == 0 {
			return states, ctx.Err()
		}
		for _, n := range nodes {
			if active == limit || ctx.Err() != nil {
				break
			}
			if states[n.ID].State != "pending" {
				continue
			}
			free := true
			for _, p := range n.DependsOn {
				if states[p].State != "succeeded" {
					free = false
					break
				}
			}
			for _, k := range n.Locks {
				if locks[k] {
					free = false
					break
				}
			}
			if !free {
				continue
			}
			for _, k := range n.Locks {
				locks[k] = true
			}
			states[n.ID] = Outcome{State: "running"}
			active++
			go func(n Node) {
				result := Outcome{State: "succeeded"}
				if err := execute(ctx, n.ID); err != nil {
					result = Outcome{"failed", "execution: " + err.Error()}
				} else if err := verify(ctx, n.ID); err != nil {
					result = Outcome{"failed", "verification: " + err.Error()}
				}
				done <- completion{n, result}
			}(n)
		}
		if active == 0 {
			break
		}
		c := <-done
		active--
		states[c.node.ID] = c.outcome
		for _, k := range c.node.Locks {
			delete(locks, k)
		}
	}
	failures := 0
	for _, id := range ready {
		o := states[id]
		if o.State == "failed" {
			failures++
		}
		if o.State == "pending" {
			states[id] = Outcome{"blocked", "upstream task did not pass verification"}
		}
	}
	if failures > 0 {
		return states, fmt.Errorf("%d task(s) failed", failures)
	}
	return states, nil
}
