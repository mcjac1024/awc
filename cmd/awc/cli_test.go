package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRestartHelpNeverInvokesService(t *testing.T) {
	for _, args := range [][]string{
		{"restart", "--help"},
		{"service", "restart", "--help"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			called := false
			var output bytes.Buffer
			handled := dispatchWithService(context.Background(), args, func(context.Context, []string) bool {
				called = true
				return true
			}, &output)
			if !handled || called {
				t.Fatalf("help request reached service handler: handled=%v called=%v", handled, called)
			}
			if !strings.Contains(output.String(), "awc restart") {
				t.Fatalf("missing restart usage: %q", output.String())
			}
		})
	}
}
