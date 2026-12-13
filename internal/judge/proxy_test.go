package judge_test

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/judge"
	"github.com/anthropics/anthropic-sdk-go"
)

const proxyChildEnv = "AGENTMARK_TEST_JUDGE_PROXY_CHILD"

func TestAnthropicClientTunnelsThroughHTTPSProxy(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	connectTargets := make(chan string, 1)
	go refuseConnect(listener, connectTargets)

	child := exec.Command(os.Args[0], "-test.run=^TestAnthropicClientChild$")
	child.Env = append(os.Environ(), proxyChildEnv+"=1", "HTTPS_PROXY=http://agent:test-token@"+listener.Addr().String(), "NO_PROXY=")
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}

	select {
	case target := <-connectTargets:
		if target != "api.anthropic.com:443" {
			t.Fatalf("proxy saw CONNECT %q, want api.anthropic.com:443", target)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the judge client never used HTTPS_PROXY, so a vault proxy would be bypassed")
	}
}

func TestAnthropicClientChild(t *testing.T) {
	if os.Getenv(proxyChildEnv) == "" {
		t.Skip("runs only as a child of TestAnthropicClientTunnelsThroughHTTPSProxy")
	}
	client := judge.NewAnthropic("test-placeholder", judge.Backoff{Attempts: 1})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = client.Send(ctx, anthropic.MessageNewParams{Model: anthropic.ModelClaudeSonnet4_5, MaxTokens: 1})
}

func refuseConnect(listener net.Listener, targets chan<- string) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			request, err := http.ReadRequest(bufio.NewReader(conn))
			if err != nil || request.Method != http.MethodConnect {
				return
			}
			select {
			case targets <- request.Host:
			default:
			}
			_, _ = conn.Write([]byte("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n"))
		}()
	}
}
