package grade

import (
	"context"
	"sync"

	"github.com/Barney241/agentmark/taskpack"
)

type ImageProvider struct {
	Docker *Docker
}

var imageLocks sync.Map

func lockImage(image string) func() {
	value, _ := imageLocks.LoadOrStore(image, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (p ImageProvider) HasPath(ctx context.Context, image, path string) (bool, error) {
	return p.Docker.HasPath(ctx, image, path)
}

func (p ImageProvider) Ensure(ctx context.Context, task *taskpack.Task) (string, error) {
	image := task.GradingImage()
	unlock := lockImage(image)
	defer unlock()
	exists, err := p.Docker.ImageExists(ctx, image)
	if err != nil {
		return "", err
	}
	if exists {
		return "", nil
	}
	if task.HasDockerfile() {
		if err := p.Docker.Build(ctx, task.Dir, image, buildContextExclusions()); err != nil {
			return "", err
		}
		return "built " + image, nil
	}
	if err := p.Docker.Pull(ctx, image); err != nil {
		return "", err
	}
	return "pulled " + image, nil
}

func buildContextExclusions() []string {
	return []string{".git", taskpack.SolutionFile, taskpack.OptimalFile, taskpack.RubricFile, taskpack.TrialsDir}
}
