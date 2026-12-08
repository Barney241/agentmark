package judge

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const RequestTimeout = 120 * time.Second

var ErrUnavailable = errors.New("claude api unavailable")

type Backoff struct {
	Attempts int
	Base     time.Duration
	Cap      time.Duration
	Sleep    func(ctx context.Context, d time.Duration) error
}

var DefaultBackoff = Backoff{Attempts: 4, Base: 2 * time.Second, Cap: 30 * time.Second, Sleep: sleepContext}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (b Backoff) delay(attempt int) time.Duration {
	ceiling := b.Base << attempt
	if ceiling <= 0 || ceiling > b.Cap {
		ceiling = b.Cap
	}
	return time.Duration(rand.Int64N(int64(ceiling) + 1))
}

type Anthropic struct {
	client  anthropic.Client
	backoff Backoff
}

func NewAnthropic(apiKey string, backoff Backoff, opts ...option.RequestOption) *Anthropic {
	base := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(RequestTimeout),
	}
	return &Anthropic{client: anthropic.NewClient(append(base, opts...)...), backoff: backoff}
}

func (a *Anthropic) Send(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
	var lastErr error
	for attempt := 0; attempt < a.backoff.Attempts; attempt++ {
		if attempt > 0 {
			if err := a.backoff.Sleep(ctx, a.backoff.delay(attempt-1)); err != nil {
				return nil, err
			}
		}
		message, err := a.client.Messages.New(ctx, params)
		if err == nil {
			return message, nil
		}
		if !Transient(err) || ctx.Err() != nil {
			return nil, err
		}
		lastErr = err
	}
	return nil, fmt.Errorf("%w after %d attempts: %w", ErrUnavailable, a.backoff.Attempts, lastErr)
}

func Transient(err error) bool {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		status := apiErr.StatusCode
		return status == http.StatusRequestTimeout || status == http.StatusConflict || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)
}
