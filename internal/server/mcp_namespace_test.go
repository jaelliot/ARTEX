package server

import (
	"context"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/internal/db"
)

func TestConnectMCPRejectsAmbiguousNamespace(t *testing.T) {
	for _, transport := range []string{"stdio", "http", "sse"} {
		for _, name := range []string{"review__internal", "review_"} {
			_, err := connectMCP(context.Background(), &db.MCPServer{Name: name, Transport: transport})
			if err == nil || !strings.Contains(err.Error(), "server name") {
				t.Fatalf("%s accepted ambiguous namespace %q: %v", transport, name, err)
			}
		}
	}
}
