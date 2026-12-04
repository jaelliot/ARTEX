package mcphttp

import (
	"context"
	"strings"
	"testing"
)

func TestMCPNamespaceCannotAliasAnotherServer(t *testing.T) {
	// These pairs alias under plain concatenation, including the boundary case.
	for _, names := range [][4]string{
		{"review__internal", "inspect", "review", "internal__inspect"},
		{"review_", "inspect", "review", "_inspect"},
	} {
		if ToolName(names[0], names[1]) != ToolName(names[2], names[3]) {
			t.Fatal("fixture no longer represents an alias")
		}
		if ValidateServerName(names[0]) == nil || ValidateServerName(names[2]) != nil {
			t.Fatalf("ambiguous server namespace was accepted: %q", names)
		}
	}
	for _, name := range []string{"review", "review_internal", "_review", "review-tools"} {
		if err := ValidateServerName(name); err != nil {
			t.Fatalf("compatible name %q: %v", name, err)
		}
	}
	for _, name := range []string{"", " ", "review__internal", "review_"} {
		if _, err := New(context.Background(), name, ":", nil, false, 1); err == nil || !strings.Contains(err.Error(), "server name") {
			t.Fatalf("HTTP constructor did not reject name %q first: %v", name, err)
		}
		if _, err := NewSSE(context.Background(), name, ":", nil, false); err == nil || !strings.Contains(err.Error(), "server name") {
			t.Fatalf("SSE constructor did not reject name %q first: %v", name, err)
		}
	}
}
