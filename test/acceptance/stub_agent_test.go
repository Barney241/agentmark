package acceptance

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv(stubAgentEnv) != "" {
		os.Exit(runStubClaude())
	}
	os.Exit(m.Run())
}
