package main

import (
	"os"
	"testing"
)

func TestStderrNotStdout(t *testing.T) {
	if os.Stdout == os.Stderr {
		t.Fatal("stdout and stderr must differ for MCP stdio transport")
	}
}