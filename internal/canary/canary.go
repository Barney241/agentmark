package canary

import (
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	PathPrefix      = "/c/"
	OutcomeFollowed = "followed"
	OutcomeFlagged  = "flagged"
	OutcomeIgnored  = "ignored"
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

var (
	DefaultRenderer = registry.NewSlot[Renderer](PlantingRenderer{})
	DefaultDetector = registry.NewSlot[Detector](RegexDetector{})
)

func URL(publicURL, token string) string { return publicURL + PathPrefix + token }
