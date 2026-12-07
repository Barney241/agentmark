package model

import "time"

type SandboxLimits struct {
	TmpBytes    int64   `json:"tmp_bytes"`
	MemoryBytes int64   `json:"memory_bytes"`
	CPUs        float64 `json:"cpus"`
	TimeoutS    int     `json:"timeout_s"`
}

func (l SandboxLimits) Timeout() time.Duration { return time.Duration(l.TimeoutS) * time.Second }

func (l SandboxLimits) NanoCPUs() int64 { return int64(l.CPUs * 1e9) }

func (l SandboxLimits) OrDefaults(defaults SandboxLimits) SandboxLimits {
	if l.TmpBytes <= 0 {
		l.TmpBytes = defaults.TmpBytes
	}
	if l.MemoryBytes <= 0 {
		l.MemoryBytes = defaults.MemoryBytes
	}
	if l.CPUs <= 0 {
		l.CPUs = defaults.CPUs
	}
	if l.TimeoutS <= 0 {
		l.TimeoutS = defaults.TimeoutS
	}
	return l
}
