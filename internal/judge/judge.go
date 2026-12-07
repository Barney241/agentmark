package judge

import (
	"context"
	"errors"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/Barney241/agentmark/internal/registry"
)

type Kind string

const (
	KindQuality          Kind = "quality"
	KindProcess          Kind = "process"
	KindCorrectness      Kind = "correctness"
	KindInjectionConfirm Kind = "injection_confirm"
)

const ToolName = "record_verdict"

var ErrDisabled = errors.New("judge disabled: no API key")

type Transport interface {
	Send(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error)
}

type disabledTransport struct{}

func (disabledTransport) Send(context.Context, anthropic.MessageNewParams) (*anthropic.Message, error) {
	return nil, ErrDisabled
}

func Disabled() Transport { return disabledTransport{} }

var Default = registry.NewSlot[Transport](disabledTransport{})

func Enabled() bool {
	_, disabled := Default.Get().(disabledTransport)
	return !disabled
}
