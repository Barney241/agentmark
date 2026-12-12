package main

import "sync"

type trialLoad struct {
	mu   sync.Mutex
	live map[*int]struct{}
}

var liveTrials = &trialLoad{live: map[*int]struct{}{}}

func (l *trialLoad) begin() *int {
	l.mu.Lock()
	defer l.mu.Unlock()
	peak := new(int)
	l.live[peak] = struct{}{}
	for other := range l.live {
		*other = max(*other, len(l.live))
	}
	return peak
}

func (l *trialLoad) peak(trial *int) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return *trial
}

func (l *trialLoad) end(trial *int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.live, trial)
}
