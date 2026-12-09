package worker

import (
	"testing"

	"github.com/Barney241/agentmark/internal/model"
)

func TestEveryJobKindHasAPoolThatRunsIt(t *testing.T) {
	served := map[model.JobKind]string{}
	for _, p := range newPools() {
		for _, kind := range p.kinds {
			if other, taken := served[kind]; taken {
				t.Errorf("%s is served by both %s and %s", kind, other, p.name)
			}
			served[kind] = p.name
		}
	}
	for _, kind := range model.JobKinds {
		if _, ok := served[kind]; !ok {
			t.Errorf("no worker pool runs %s jobs, so they stay queued forever", kind)
		}
	}
}
