package workflow

import (
	"strings"
	"testing"
)

func TestIndentedCheckerContractReachesRuntime(t *testing.T) {
	steps := parseProcedureLines([]string{"1. Write the checker.", "   - Return [] on success.", "   - Return diagnostic strings on failure.", "2. Save it."})
	if len(steps) != 2 || !strings.Contains(steps[0].Text, "Return [] on success.") || !strings.Contains(steps[0].Text, "diagnostic strings") {
		t.Fatal(steps)
	}
}
