package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunFailsFastOnMissingConfig(t *testing.T) {
	err := run(context.Background(), func(string) string { return "" }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("want clear config error, got %v", err)
	}
}
