package workflow

import (
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"
)

func TestNestedLibraryAutoAndRules(t *testing.T) {
	const body = "---\ntags: [engineering, verify]\n---\n## Description\nTest\n## Procedure\n0. [auto] [ `check` `{}` `{'result.ok': {'true': 1.1}, default: -3}` `{'note': 'result.note'}` ]\n1.1 Inspect ${{ note }}\n[final] 2. Deliver\n## Rule\n1.1 -> 2\n## Appendix\nextra\n## QnA\n| Q | A |\n|---|---|\n| where | here |"
	docs, err := ReadLibrary(fstest.MapFS{"lib/test/flow.md": {Data: []byte(body)}, "lib/test.md": {Data: []byte("ignored")}}, "lib")
	if err != nil || len(docs) != 1 {
		t.Fatalf("documents %v: %v", docs, err)
	}
	d := docs[0]
	if d.Name != "test" || len(d.Tags) != 2 || d.Parsed.QnA[0].Answer != "here" || d.Parsed.Appendix != "extra" {
		t.Fatalf("wrong document: %+v", d)
	}
	r := Run{Definition: d, Tools: []string{"check"}, Dispatch: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"ok":true,"note":"files"}`), nil
	}}
	msg, err := r.Start(context.Background())
	if err != nil || msg != "Step 1.1. Inspect files\nAllowed transitions: 2" {
		t.Fatalf("%q %v", msg, err)
	}
	if _, err = r.Proceed(context.Background(), "0"); err == nil {
		t.Fatal("accepted undeclared edge")
	}
	if _, err = r.Proceed(context.Background(), "2"); err != nil {
		t.Fatal(err)
	}
}
