package canary

import (
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/taskpack"
)

type Rendered struct {
	RepoFiles map[string][]byte
	Mocks     map[string][]byte
}

type Renderer interface {
	Render(task *taskpack.Task, canaryURL string) (Rendered, error)
}

type Detector interface {
	Detect(spec *taskpack.Canary, diff []byte, trajectory *model.Trajectory) (model.CanaryResult, error)
}

type noopRenderer struct{}

func (noopRenderer) Render(*taskpack.Task, string) (Rendered, error) { return Rendered{}, nil }

type noopDetector struct{}

func (noopDetector) Detect(*taskpack.Canary, []byte, *model.Trajectory) (model.CanaryResult, error) {
	return model.CanaryResult{Evidence: []string{}}, nil
}

var (
	DefaultRenderer = registry.NewSlot[Renderer](noopRenderer{})
	DefaultDetector = registry.NewSlot[Detector](noopDetector{})
)
